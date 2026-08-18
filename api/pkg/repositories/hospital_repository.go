package repositories

import (
	"context"

	"github.com/NdoleStudio/httpsms/pkg/entities"
	"github.com/google/uuid"
)

// HospitalRepository queries Hospital and CapacityUnit data.
// All methods are READ-ONLY from the SMS feature's perspective —
// capacity state is managed by the existing Setu web/app flows.
type HospitalRepository interface {
	// FindByID returns a Hospital by its primary key
	FindByID(ctx context.Context, id uuid.UUID) (*entities.Hospital, error)

	// FindNearbyWithCapacity returns active hospitals that have a matching
	// RequirementCode, ordered by distance (ascending).  Only hospitals with
	// CapacityState AVAILABLE or LIMITED are returned; UNAVAILABLE are excluded.
	// radiusKm is a soft cap — implementations may widen the search if fewer
	// than minResults are found.
	FindNearbyWithCapacity(ctx context.Context, params NearbyCapacityParams) ([]*entities.HospitalMatch, error)
}

// NearbyCapacityParams is the parameter set for the geo + capability query
type NearbyCapacityParams struct {
	RequirementCode string  // e.g. "ICU"
	Latitude        float64 // query origin
	Longitude       float64 // query origin
	RadiusKm        float64 // initial search radius (e.g. 25)
	Limit           int     // max results to return (e.g. 3)
}
