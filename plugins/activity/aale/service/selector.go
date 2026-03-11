package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/iassist/lms/plugins/activity/aale/engine"
	"github.com/iassist/lms/plugins/activity/aale/models"
)

// Selector wraps the engine's CAT item-selection functions with service-layer
// concerns: loading IRT params from the repository, applying content
// constraints, and generating selection diagnostics.
type Selector struct {
	profileRepo interface {
		GetCalibration(ctx context.Context, questionID uuid.UUID) (*models.ItemCalibration, error)
	}
}

// NewSelector creates a Selector with access to the calibration repository.
func NewSelector(profileRepo interface {
	GetCalibration(ctx context.Context, questionID uuid.UUID) (*models.ItemCalibration, error)
}) *Selector {
	return &Selector{profileRepo: profileRepo}
}

// SelectionResult contains the chosen item and diagnostic information.
type SelectionResult struct {
	// ChosenID is the question ID selected by MFI.
	ChosenID string
	// Information is the Fisher information of the chosen item at theta.
	Information float64
	// RankedPool is the full ranked list for diagnostics (may be empty).
	RankedPool []engine.RankedCandidate
	// PoolSize is the total number of un-used candidates.
	PoolSize int
}

// Select runs the MFI criterion to choose the best next item.
// If includeDiagnostics is true, the full ranked pool is populated in the result.
func (sel *Selector) Select(
	ctx context.Context,
	theta float64,
	candidates []QuestionCandidate,
	usedIDs map[uuid.UUID]bool,
	includeDiagnostics bool,
) SelectionResult {
	pool := sel.buildPool(ctx, candidates, usedIDs)

	if includeDiagnostics {
		ranked := engine.RankByInformation(theta, pool)
		if len(ranked) == 0 {
			return SelectionResult{PoolSize: 0}
		}
		return SelectionResult{
			ChosenID:    ranked[0].ID,
			Information: ranked[0].Information,
			RankedPool:  ranked,
			PoolSize:    len(ranked),
		}
	}

	chosen, _ := engine.SelectNextItem(theta, pool)
	return SelectionResult{
		ChosenID:    chosen.ID,
		Information: engine.FisherInformation(theta, chosen.Params),
		PoolSize:    countUnused(pool),
	}
}

// SelectConstrained runs content-balanced item selection.
func (sel *Selector) SelectConstrained(
	ctx context.Context,
	theta float64,
	candidates []QuestionCandidate,
	usedIDs map[uuid.UUID]bool,
	administered []engine.CandidateWithCategory,
	constraints []engine.ContentConstraint,
) SelectionResult {
	pool := sel.buildPoolWithCategory(ctx, candidates, usedIDs)
	chosen, _ := engine.SelectNextItemConstrained(theta, pool, administered, constraints)
	return SelectionResult{
		ChosenID:    chosen.ID,
		Information: engine.FisherInformation(theta, chosen.Params),
		PoolSize:    countUnusedCC(pool),
	}
}

// EstimateRemainingItems estimates how many more items are needed to reach
// the target SE given current accumulated information.
func (sel *Selector) EstimateRemainingItems(
	ctx context.Context,
	theta float64,
	currentInfo float64,
	targetSE float64,
	candidates []QuestionCandidate,
	usedIDs map[uuid.UUID]bool,
) int {
	pool := sel.buildPool(ctx, candidates, usedIDs)
	return engine.ExpectedItemsToTargetSE(theta, currentInfo, targetSE, pool)
}

// ─────────────────────────────────────────────────────────────────────────────
// Helpers
// ─────────────────────────────────────────────────────────────────────────────

func (sel *Selector) buildPool(ctx context.Context, candidates []QuestionCandidate, usedIDs map[uuid.UUID]bool) []engine.Candidate {
	pool := make([]engine.Candidate, 0, len(candidates))
	for _, c := range candidates {
		params := sel.paramsFor(ctx, c)
		pool = append(pool, engine.Candidate{
			ID:     c.ID.String(),
			Params: params,
			Used:   usedIDs[c.ID],
		})
	}
	return pool
}

func (sel *Selector) buildPoolWithCategory(ctx context.Context, candidates []QuestionCandidate, usedIDs map[uuid.UUID]bool) []engine.CandidateWithCategory {
	pool := make([]engine.CandidateWithCategory, 0, len(candidates))
	for _, c := range candidates {
		params := sel.paramsFor(ctx, c)
		pool = append(pool, engine.CandidateWithCategory{
			Candidate: engine.Candidate{
				ID:     c.ID.String(),
				Params: params,
				Used:   usedIDs[c.ID],
			},
			CategoryID: c.CategoryID.String(),
		})
	}
	return pool
}

func (sel *Selector) paramsFor(ctx context.Context, c QuestionCandidate) engine.ItemParams {
	cal, err := sel.profileRepo.GetCalibration(ctx, c.ID)
	if err == nil && cal != nil && !cal.IsSeeded {
		return engine.ItemParams{A: cal.ParamA, B: cal.ParamB, C: cal.ParamC}
	}
	return engine.DefaultItemParamsForDifficulty(c.Difficulty)
}

func countUnused(pool []engine.Candidate) int {
	n := 0
	for _, c := range pool {
		if !c.Used {
			n++
		}
	}
	return n
}

func countUnusedCC(pool []engine.CandidateWithCategory) int {
	n := 0
	for _, c := range pool {
		if !c.Used {
			n++
		}
	}
	return n
}
