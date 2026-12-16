package main

import "github.com/LukeSkywalker68/BadgARR/internal/badgekit"

// Shared with the Silo plug-in (internal/badgekit).
type (
	Target        = badgekit.Target
	Assignment    = badgekit.Assignment
	RatingSetting = badgekit.RatingSetting
	SyncApply     = badgekit.Apply
	SyncPayload   = badgekit.SyncPayload
	SyncReport    = badgekit.SyncReport
)

var (
	Targets          = badgekit.Targets
	BadgeLabels      = badgekit.BadgeLabels
	DefaultPositions = badgekit.DefaultPositions
	targetByID       = badgekit.TargetByID
)
