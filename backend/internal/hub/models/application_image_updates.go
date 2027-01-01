package models

import (
	"slices"
	"time"
)

type ImageUpdateStatus string

const (
	ImageUpdateUpToDate ImageUpdateStatus = "up_to_date"
	// ImageUpdateWaiting is a new image that waits for the minimum release age.
	ImageUpdateWaiting ImageUpdateStatus = "waiting"
	// ImageUpdateBlocked is a new image held back until the configuration is fixed.
	ImageUpdateBlocked ImageUpdateStatus = "blocked"
	ImageUpdateUpdated ImageUpdateStatus = "updated"
	ImageUpdateFailed  ImageUpdateStatus = "failed"
	// ImageUpdateAvailable is a new image an image pull would update to, found
	// by a check that doesn't pull.
	ImageUpdateAvailable ImageUpdateStatus = "available"
	// ImageUpdateDisabled is the image of a service whose automatic image
	// updates are turned off. The API shows it instead of the stored status.
	ImageUpdateDisabled ImageUpdateStatus = "disabled"
)

// ApplicationImageUpdate is the update state of the image of one compose
// service, as of the last image check of the agent.
type ApplicationImageUpdate struct {
	ApplicationId  string            `gorm:"type:text;primaryKey"`
	Application    Application       `gorm:"foreignKey:ApplicationId;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Service        string            `gorm:"type:text;primaryKey"`
	Image          string            `gorm:"type:text;not null"`
	Status         ImageUpdateStatus `gorm:"type:text;not null"`
	CurrentDigest  string            `gorm:"type:text;not null;default:''"`
	CurrentVersion string            `gorm:"type:text;not null;default:''"`
	NewDigest      string            `gorm:"type:text;not null;default:''"`
	NewVersion     string            `gorm:"type:text;not null;default:''"`
	PushedAt       *time.Time        `gorm:"type:timestamp"`
	// FirstSeen means PushedAt is when the agent first saw the new image, as
	// its registry has no push time.
	FirstSeen         bool       `gorm:"not null;default:false"`
	EligibleAt        *time.Time `gorm:"type:timestamp"`
	MinimumAgeSeconds int64      `gorm:"not null;default:0"`
	// MinimumAgeEnforced means the global minimum raised MinimumAgeSeconds.
	MinimumAgeEnforced bool      `gorm:"not null;default:false"`
	Reason             string    `gorm:"type:text;not null;default:''"`
	CheckedAt          time.Time `gorm:"not null"`
}

func (ApplicationImageUpdate) TableName() string { return "application_image_updates" }

// DisplayedStatus shows the image of a service without automatic updates as
// disabled, unless its check failed, as its other fields are then outdated, or
// a pull that named the service waits for its release age.
func (u *ApplicationImageUpdate) DisplayedStatus(app *Application) ImageUpdateStatus {
	switch u.Status {
	case ImageUpdateFailed, ImageUpdateWaiting, ImageUpdateBlocked:
		return u.Status
	}
	if slices.Contains(app.AutoUpdateDisabledServices, u.Service) {
		return ImageUpdateDisabled
	}
	return u.Status
}

// ApplicationImageCheck is the outcome of the last image check of an
// application, kept apart from its images as a check may find none.
type ApplicationImageCheck struct {
	ApplicationId string      `gorm:"type:text;primaryKey"`
	Application   Application `gorm:"foreignKey:ApplicationId;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	// CheckedAt is when the last check succeeded, nil before the first one.
	CheckedAt *time.Time `gorm:"type:timestamp"`
	// Error is why the last check failed, empty after a success.
	Error string `gorm:"type:text;not null;default:''"`
}

func (ApplicationImageCheck) TableName() string { return "application_image_checks" }
