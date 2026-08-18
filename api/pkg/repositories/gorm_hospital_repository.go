package repositories

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// gormHospitalRepository is the GORM implementation of HospitalRepository
type gormHospitalRepository struct {
	logger telemetry.Logger
	tracer telemetry.Tracer
	db     *gorm.DB
}

// NewGormHospitalRepository creates the GORM version of HospitalRepository
func NewGormHospitalRepository(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	db *gorm.DB,
) HospitalRepository {
	return &gormHospitalRepository{
		logger: logger.WithService(fmt.Sprintf("%T", &gormHospitalRepository{})),
		tracer: tracer,
		db:     db,
	}
}

// FindByID returns a Hospital by primary key
func (r *gormHospitalRepository) FindByID(ctx context.Context, id uuid.UUID) (*entities.Hospital, error) {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	var hospital entities.Hospital
	err := r.db.WithContext(ctx).
		Preload("CapacityUnits").
		Where("id = ?", id).
		First(&hospital).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.NewErrorWithCodef(ErrCodeNotFound, "hospital not found [%s]", id))
	}
	if err != nil {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot find hospital [%s]", id))
	}
	return &hospital, nil
}

// FindNearbyWithCapacity returns hospitals near the given point that have
// the requested capability and are not UNAVAILABLE, ranked by distance.
//
// Distance is computed in-process using the Haversine formula.
// For production deployments with large hospital datasets, replace this
// with a PostGIS ST_DWithin query for O(log n) performance.
func (r *gormHospitalRepository) FindNearbyWithCapacity(ctx context.Context, params NearbyCapacityParams) ([]*entities.HospitalMatch, error) {
	ctx, span := r.tracer.Start(ctx)
	defer span.End()

	limit := params.Limit
	if limit <= 0 {
		limit = 3
	}
	radiusKm := params.RadiusKm
	if radiusKm <= 0 {
		radiusKm = 25
	}

	// Load all active hospitals with the required capacity unit in the correct states
	var rows []struct {
		HospitalID      uuid.UUID             `gorm:"column:hospital_id"`
		HospitalName    string                `gorm:"column:name"`
		ContactNumber   string                `gorm:"column:contact_number"`
		AddressLine     string                `gorm:"column:address_line"`
		Pincode         string                `gorm:"column:pincode"`
		Latitude        float64               `gorm:"column:latitude"`
		Longitude       float64               `gorm:"column:longitude"`
		CuID            uuid.UUID             `gorm:"column:cu_id"`
		RequirementCode string                `gorm:"column:requirement_code"`
		State           entities.CapacityState `gorm:"column:state"`
	}

	err := r.db.WithContext(ctx).
		Table("hospitals h").
		Select(`h.id AS hospital_id, h.name, h.contact_number, h.address_line,
		        h.pincode, h.latitude, h.longitude,
		        cu.id AS cu_id, cu.requirement_code, cu.state`).
		Joins("JOIN capacity_units cu ON cu.hospital_id = h.id").
		Where("h.active = true").
		Where("cu.requirement_code = ?", params.RequirementCode).
		Where("cu.state IN ?", []entities.CapacityState{
			entities.CapacityStateAvailable,
			entities.CapacityStateLimited,
		}).
		Scan(&rows).Error
	if err != nil {
		return nil, r.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err, "cannot query hospitals for requirement [%s]", params.RequirementCode))
	}

	// Compute Haversine distances and filter by radius
	type ranked struct {
		match      *entities.HospitalMatch
		distanceKm float64
	}
	var candidates []ranked

	for _, row := range rows {
		dist := haversineKm(params.Latitude, params.Longitude, row.Latitude, row.Longitude)
		if dist > radiusKm {
			continue
		}
		h := entities.Hospital{
			ID:            row.HospitalID,
			Name:          row.HospitalName,
			ContactNumber: row.ContactNumber,
			AddressLine:   row.AddressLine,
			Pincode:       row.Pincode,
			Latitude:      row.Latitude,
			Longitude:     row.Longitude,
		}
		cu := entities.CapacityUnit{
			ID:              row.CuID,
			HospitalID:      row.HospitalID,
			RequirementCode: row.RequirementCode,
			State:           row.State,
		}
		candidates = append(candidates, ranked{
			match: &entities.HospitalMatch{
				Hospital:     h,
				CapacityUnit: cu,
				DistanceKm:   dist,
			},
			distanceKm: dist,
		})
	}

	// Sort by distance ascending (simple insertion sort is fine for ≤ ~100 candidates)
	for i := 1; i < len(candidates); i++ {
		key := candidates[i]
		j := i - 1
		for j >= 0 && candidates[j].distanceKm > key.distanceKm {
			candidates[j+1] = candidates[j]
			j--
		}
		candidates[j+1] = key
	}

	// Trim to requested limit
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	results := make([]*entities.HospitalMatch, len(candidates))
	for i, c := range candidates {
		results[i] = c.match
	}
	return results, nil
}

// haversineKm returns the great-circle distance in kilometres between two
// (latitude, longitude) pairs using the Haversine formula.
func haversineKm(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKm = 6371.0
	dLat := toRad(lat2 - lat1)
	dLon := toRad(lon2 - lon1)
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(toRad(lat1))*math.Cos(toRad(lat2))*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKm * c
}

func toRad(deg float64) float64 {
	return deg * math.Pi / 180
}
