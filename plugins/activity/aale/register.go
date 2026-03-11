package aale

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/iassist/lms/plugins"
	"github.com/iassist/lms/plugins/activity/aale/block"
	"github.com/iassist/lms/plugins/activity/aale/service"
)

// Register wires up and registers all AALE components with the plugin registry.
//
// Call this from your application startup (e.g. cmd/server/main.go) after
// the database pool and logger are initialised:
//
//	if err := aale.Register(registry, db, logger); err != nil {
//	    log.Fatal(err)
//	}
//
// AALE registers two plugins:
//  1. The "aale" ActivityPlugin — the adaptive quiz activity.
//  2. The "aale_ability_meter" BlockPlugin — the sidebar ability meter widget.
//
// The service.Dependencies.QuestionBank and .Gradebook fields must be
// satisfied by the calling application (passed via deps).
func Register(registry *plugins.Registry, deps service.Dependencies) error {
	// 1. Activity plugin
	activityPlugin := New(deps)
	if err := registry.RegisterActivity(activityPlugin); err != nil {
		return fmt.Errorf("aale register activity: %w", err)
	}
	deps.Logger.Info("aale: activity plugin registered")

	// 2. Block plugin
	blockPlugin := block.NewAbilityBlock(deps.DB)
	if err := registry.RegisterBlock(blockPlugin); err != nil {
		return fmt.Errorf("aale register block: %w", err)
	}
	deps.Logger.Info("aale: ability-meter block plugin registered")

	return nil
}

// MustRegister is like Register but panics on error.
// Useful in test setups where a startup failure should immediately abort.
func MustRegister(registry *plugins.Registry, db *pgxpool.Pool, qb service.QuestionBankPort, gb service.GradebookPort, logger *zap.Logger) {
	deps := service.Dependencies{
		DB:           db,
		QuestionBank: qb,
		Gradebook:    gb,
		Logger:       logger,
	}
	if err := Register(registry, deps); err != nil {
		panic(err)
	}
}
