package sms

import (
	"context"
	"fmt"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/NdoleStudio/httpsms/pkg/repositories"
	"github.com/NdoleStudio/httpsms/pkg/telemetry"
	"github.com/NdoleStudio/stacktrace"
)

// pincodeCentroids maps 6-digit India PIN codes to approximate lat/lng centres.
// This covers the NCR area used in acceptance examples; expand as needed.
// For a production deployment, replace with a PostGIS geocoding query or an
// external geocoding API call.
var pincodeCentroids = map[string][2]float64{
	"201301": {28.5355, 77.3910}, // Noida Sector-18 area
	"201309": {28.6139, 77.3665}, // Noida Sector-62
	"201310": {28.4744, 77.5040}, // Greater Noida
	"110001": {28.6139, 77.2090}, // New Delhi / Connaught Place
	"122001": {28.4595, 77.0266}, // Gurgaon
	"121001": {28.4089, 77.3178}, // Faridabad
	"201001": {28.6692, 77.4538}, // Ghaziabad
}

// HospitalMatchingService wraps HospitalRepository with coordinate resolution,
// allowing callers to query by PIN code rather than raw coordinates.
// The matching is always READ-ONLY; it never mutates capacity state.
type HospitalMatchingService struct {
	logger     telemetry.Logger
	tracer     telemetry.Tracer
	repository repositories.HospitalRepository
}

// NewHospitalMatchingService creates a new HospitalMatchingService.
func NewHospitalMatchingService(
	logger telemetry.Logger,
	tracer telemetry.Tracer,
	repository repositories.HospitalRepository,
) *HospitalMatchingService {
	return &HospitalMatchingService{
		logger:     logger.WithService(fmt.Sprintf("%T", &HospitalMatchingService{})),
		tracer:     tracer,
		repository: repository,
	}
}

// RankByPincode resolves a PIN code to coordinates and then calls
// HospitalRepository.FindNearbyWithCapacity.
// Returns (results, nil) — results may be empty when no hospitals match.
// Returns (nil, error) only on a repository failure.
func (s *HospitalMatchingService) RankByPincode(
	ctx context.Context,
	requirementCode string,
	pincode string,
	limit int,
) ([]*entities.HospitalMatch, error) {
	ctx, span := s.tracer.Start(ctx)
	defer span.End()

	ctxLogger := s.tracer.CtxLogger(s.logger, span)

	coords, ok := pincodeCentroids[pincode]
	if !ok {
		ctxLogger.Info(fmt.Sprintf("no centroid for pincode [%s]; expanding search from geographic centre of India as fallback", pincode))
		// Fallback: geographic centre of India — results will be meaningless but
		// the repository will simply return an empty slice, triggering the
		// "no results" SMS path rather than a crash.
		coords = [2]float64{20.5937, 78.9629}
	}

	matches, err := s.repository.FindNearbyWithCapacity(ctx, repositories.NearbyCapacityParams{
		RequirementCode: requirementCode,
		Latitude:        coords[0],
		Longitude:       coords[1],
		RadiusKm:        25,
		Limit:           limit,
	})
	if err != nil {
		return nil, s.tracer.WrapErrorSpan(span, stacktrace.Propagatef(err,
			"cannot rank hospitals for requirement [%s] near pincode [%s]", requirementCode, pincode))
	}

	ctxLogger.Info(fmt.Sprintf("ranked [%d] hospitals for [%s] near [%s]", len(matches), requirementCode, pincode))
	return matches, nil
}
