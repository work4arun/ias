// cat.go — Computerized Adaptive Testing (CAT) item-selection algorithm.
//
// The CAT loop works as follows:
//
//  1. Maintain a current ability estimate θ̂ (starts at 0.0 / prior mean).
//  2. From the unused item pool, choose the question with maximum Fisher
//     Information at θ̂ (Maximum Fisher Information criterion, MFI).
//  3. Present that question; receive a response (correct / wrong).
//  4. Update θ̂ using EAP or MLE.
//  5. Evaluate stopping criteria; if not met, goto 2.
//
// Alternative item-selection strategies (not implemented here but easy to add):
//   - Maximum Posterior Weighted Information (MPWI)
//   - Minimum Expected Posterior Variance (MEPV)
//   - Kullback-Leibler divergence maximisation
package engine

import (
	"math"
	"sort"
)

// ─────────────────────────────────────────────────────────────────────────────
// Item candidate
// ─────────────────────────────────────────────────────────────────────────────

// Candidate is an item in the pool with its associated IRT parameters.
type Candidate struct {
	// ID is the question UUID (or any opaque identifier).
	ID string
	// Params are the calibrated IRT parameters for this item.
	Params ItemParams
	// Used tracks whether this item has already been administered in this session.
	Used bool
}

// ─────────────────────────────────────────────────────────────────────────────
// MFI selection
// ─────────────────────────────────────────────────────────────────────────────

// SelectNextItem picks the un-used item from pool that has the highest Fisher
// Information at the current ability estimate theta (Maximum Fisher Information).
//
// Returns the chosen Candidate and its index in pool, or ("", -1) if all items
// have been used.
func SelectNextItem(theta float64, pool []Candidate) (chosen Candidate, idx int) {
	bestInfo := -math.MaxFloat64
	idx = -1

	for i, c := range pool {
		if c.Used {
			continue
		}
		info := FisherInformation(theta, c.Params)
		if info > bestInfo {
			bestInfo = info
			chosen = c
			idx = i
		}
	}
	return
}

// ─────────────────────────────────────────────────────────────────────────────
// Ranked selection (for diagnostics / instructor preview)
// ─────────────────────────────────────────────────────────────────────────────

// RankedCandidate pairs a Candidate with its computed information value.
type RankedCandidate struct {
	Candidate
	Information float64
	Rank        int
}

// RankByInformation returns all un-used candidates sorted by descending Fisher
// Information at theta.  Useful for instructor tooling and diagnostics.
func RankByInformation(theta float64, pool []Candidate) []RankedCandidate {
	ranked := make([]RankedCandidate, 0, len(pool))
	for _, c := range pool {
		if c.Used {
			continue
		}
		ranked = append(ranked, RankedCandidate{
			Candidate:   c,
			Information: FisherInformation(theta, c.Params),
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].Information > ranked[j].Information
	})
	for i := range ranked {
		ranked[i].Rank = i + 1
	}
	return ranked
}

// ─────────────────────────────────────────────────────────────────────────────
// Content-balanced selection
// ─────────────────────────────────────────────────────────────────────────────

// ContentConstraint limits how many items may be drawn from each content area.
type ContentConstraint struct {
	// CategoryID is the question category ID (maps to question bank categories).
	CategoryID string
	// MinItems is the minimum number of items required from this category.
	MinItems int
	// MaxItems is the maximum number of items allowed from this category.
	MaxItems int
}

// CandidateWithCategory extends Candidate with content-area metadata.
type CandidateWithCategory struct {
	Candidate
	CategoryID string
}

// SelectNextItemConstrained picks the un-used item with highest Fisher
// Information subject to content-balance constraints.
//
// If applying constraints would leave no valid candidate, it falls back to the
// unconstrained MFI selection.
func SelectNextItemConstrained(
	theta float64,
	pool []CandidateWithCategory,
	administered []CandidateWithCategory,
	constraints []ContentConstraint,
) (chosen CandidateWithCategory, idx int) {
	// Count how many items from each category have already been administered.
	usedCount := map[string]int{}
	for _, a := range administered {
		usedCount[a.CategoryID]++
	}

	// Build constraint lookup map.
	maxPerCat := map[string]int{}
	for _, c := range constraints {
		maxPerCat[c.CategoryID] = c.MaxItems
	}

	bestInfo := -math.MaxFloat64
	idx = -1

	for i, c := range pool {
		if c.Used {
			continue
		}
		// Check max-items constraint for this category.
		if max, ok := maxPerCat[c.CategoryID]; ok {
			if usedCount[c.CategoryID] >= max {
				continue
			}
		}
		info := FisherInformation(theta, c.Params)
		if info > bestInfo {
			bestInfo = info
			chosen = c
			idx = i
		}
	}

	if idx == -1 {
		// Fallback: ignore constraints.
		simpleCandidates := make([]Candidate, len(pool))
		for i, c := range pool {
			simpleCandidates[i] = c.Candidate
		}
		simpleChosen, simpleIdx := SelectNextItem(theta, simpleCandidates)
		if simpleIdx >= 0 {
			return CandidateWithCategory{Candidate: simpleChosen}, simpleIdx
		}
	}
	return
}

// ─────────────────────────────────────────────────────────────────────────────
// Expected Test Length
// ─────────────────────────────────────────────────────────────────────────────

// ExpectedItemsToTargetSE estimates how many additional items are needed to
// bring the standard error below targetSE, given the current accumulated
// information and a pool of remaining candidates.
//
// It is a greedy approximation: it sums information from the top candidates
// (ranked by MFI at the current theta) until the target is met.
func ExpectedItemsToTargetSE(
	theta float64,
	currentInfo float64,
	targetSE float64,
	pool []Candidate,
) int {
	if targetSE <= 0 {
		return 0
	}
	targetInfo := 1.0 / (targetSE * targetSE)
	if currentInfo >= targetInfo {
		return 0
	}

	ranked := RankByInformation(theta, pool)
	needed := 0
	accumulated := currentInfo
	for _, rc := range ranked {
		accumulated += rc.Information
		needed++
		if accumulated >= targetInfo {
			break
		}
	}
	return needed
}
