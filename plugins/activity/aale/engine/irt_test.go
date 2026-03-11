package engine_test

import (
	"math"
	"testing"

	"github.com/iassist/lms/plugins/activity/aale/engine"
)

// ─────────────────────────────────────────────────────────────────────────────
// IRT model tests
// ─────────────────────────────────────────────────────────────────────────────

func TestProbability_AtDifficulty(t *testing.T) {
	// When theta == b, the 3PL formula reduces to:
	// P = c + (1-c)/2 = (1+c)/2
	p := engine.ItemParams{A: 1.0, B: 0.5, C: 0.0}
	got := engine.Probability(0.5, p)
	want := 0.5
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("P(θ=b, c=0) = %.6f; want %.6f", got, want)
	}
}

func TestProbability_WithGuessing(t *testing.T) {
	// When theta == b with c=0.25: P = 0.25 + 0.75/2 = 0.625
	p := engine.ItemParams{A: 1.0, B: 0.0, C: 0.25}
	got := engine.Probability(0.0, p)
	want := 0.625
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("P(θ=b, c=0.25) = %.6f; want %.6f", got, want)
	}
}

func TestProbability_HighAbility(t *testing.T) {
	// Very high theta should approach 1.
	p := engine.ItemParams{A: 1.5, B: 0.0, C: 0.25}
	got := engine.Probability(10.0, p)
	if got < 0.999 {
		t.Errorf("P(theta=10) = %.6f; expected ≈ 1", got)
	}
}

func TestProbability_LowAbility(t *testing.T) {
	// Very low theta should approach the guessing parameter c.
	p := engine.ItemParams{A: 1.5, B: 0.0, C: 0.25}
	got := engine.Probability(-10.0, p)
	if math.Abs(got-p.C) > 0.01 {
		t.Errorf("P(theta=-10) = %.6f; expected ≈ c=%.2f", got, p.C)
	}
}

func TestFisherInformation_Positive(t *testing.T) {
	p := engine.DefaultItemParams()
	info := engine.FisherInformation(0.0, p)
	if info <= 0 {
		t.Errorf("FisherInformation should be > 0, got %.6f", info)
	}
}

func TestFisherInformation_PeakNearDifficulty(t *testing.T) {
	// Fisher information should be higher at theta ≈ b than far away.
	p := engine.ItemParams{A: 1.0, B: 1.0, C: 0.0}
	infoAt_b := engine.FisherInformation(1.0, p)
	infoFar := engine.FisherInformation(-3.0, p)
	if infoAt_b <= infoFar {
		t.Errorf("Information at θ=b (%.4f) should exceed info at θ=-3 (%.4f)", infoAt_b, infoFar)
	}
}

func TestStandardError(t *testing.T) {
	info := 4.0 // SE should be 0.5
	got := engine.StandardError(info)
	want := 0.5
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("SE(4.0) = %.6f; want %.6f", got, want)
	}
}

func TestStandardError_Zero(t *testing.T) {
	got := engine.StandardError(0)
	if !math.IsInf(got, 1) && got < 1e15 {
		t.Errorf("SE(0) should be very large / +Inf, got %.4f", got)
	}
}

func TestCalibrateB(t *testing.T) {
	// 50% correct with c=0 → b ≈ 0
	b := engine.CalibrateB(100, 50, 0.0)
	if math.Abs(b) > 0.05 {
		t.Errorf("CalibrateB(50%%, c=0) = %.4f; expected ≈ 0", b)
	}
}

func TestClampTheta(t *testing.T) {
	tests := []struct {
		in   float64
		want float64
	}{
		{5.0, 4.0},
		{-5.0, -4.0},
		{2.0, 2.0},
		{-2.0, -2.0},
	}
	for _, tt := range tests {
		got := engine.ClampTheta(tt.in)
		if got != tt.want {
			t.Errorf("ClampTheta(%.1f) = %.1f; want %.1f", tt.in, got, tt.want)
		}
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// EAP estimation tests
// ─────────────────────────────────────────────────────────────────────────────

func TestEAP_NilResponses(t *testing.T) {
	theta, sd := engine.EAP(nil, engine.DefaultEAPConfig())
	if theta != 0.0 {
		t.Errorf("EAP(nil) theta = %.4f; want 0.0", theta)
	}
	if sd != 1.0 {
		t.Errorf("EAP(nil) sd = %.4f; want 1.0", sd)
	}
}

func TestEAP_AllCorrect(t *testing.T) {
	// All correct responses should push theta positive.
	p := engine.ItemParams{A: 1.0, B: 0.0, C: 0.25}
	responses := make([]engine.Response, 10)
	for i := range responses {
		responses[i] = engine.Response{Params: p, Correct: true}
	}
	theta, _ := engine.EAP(responses, engine.DefaultEAPConfig())
	if theta <= 0.5 {
		t.Errorf("EAP(all correct) = %.4f; expected > 0.5", theta)
	}
}

func TestEAP_AllWrong(t *testing.T) {
	// All wrong responses should push theta negative.
	p := engine.ItemParams{A: 1.0, B: 0.0, C: 0.25}
	responses := make([]engine.Response, 10)
	for i := range responses {
		responses[i] = engine.Response{Params: p, Correct: false}
	}
	theta, _ := engine.EAP(responses, engine.DefaultEAPConfig())
	if theta >= -0.5 {
		t.Errorf("EAP(all wrong) = %.4f; expected < -0.5", theta)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// CAT selection tests
// ─────────────────────────────────────────────────────────────────────────────

func TestSelectNextItem_PicksMaxInfo(t *testing.T) {
	// Pool of 3 items; the medium-difficulty item should win when theta=0.
	pool := []engine.Candidate{
		{ID: "easy",   Params: engine.ItemParams{A: 1.0, B: -2.0, C: 0.25}},
		{ID: "medium", Params: engine.ItemParams{A: 1.0, B:  0.0, C: 0.25}},
		{ID: "hard",   Params: engine.ItemParams{A: 1.0, B:  2.0, C: 0.25}},
	}
	chosen, idx := engine.SelectNextItem(0.0, pool)
	if chosen.ID != "medium" {
		t.Errorf("SelectNextItem(theta=0) chose %q (idx=%d); expected \"medium\"", chosen.ID, idx)
	}
}

func TestSelectNextItem_SkipsUsed(t *testing.T) {
	pool := []engine.Candidate{
		{ID: "a", Params: engine.DefaultItemParams(), Used: true},
		{ID: "b", Params: engine.DefaultItemParams(), Used: false},
	}
	chosen, _ := engine.SelectNextItem(0.0, pool)
	if chosen.ID != "b" {
		t.Errorf("SelectNextItem should skip used items; got %q", chosen.ID)
	}
}

func TestSelectNextItem_AllUsed(t *testing.T) {
	pool := []engine.Candidate{
		{ID: "a", Params: engine.DefaultItemParams(), Used: true},
	}
	_, idx := engine.SelectNextItem(0.0, pool)
	if idx != -1 {
		t.Errorf("SelectNextItem with all-used pool should return idx=-1; got %d", idx)
	}
}

// ─────────────────────────────────────────────────────────────────────────────
// Stopping criteria tests
// ─────────────────────────────────────────────────────────────────────────────

func TestShouldStop_MinItems(t *testing.T) {
	cfg := engine.StoppingConfig{MinItems: 5, MaxItems: 20, TargetSE: 0.30}
	state := engine.SessionState{ItemsAnswered: 3, AccumulatedInfo: 100.0}
	// Only 3 items answered; should NOT stop even though precision is met.
	if engine.ShouldStop(cfg, state) {
		t.Error("ShouldStop should be false when ItemsAnswered < MinItems")
	}
}

func TestShouldStop_MaxItems(t *testing.T) {
	cfg := engine.StoppingConfig{MinItems: 5, MaxItems: 20, TargetSE: 0.30}
	state := engine.SessionState{ItemsAnswered: 20, AccumulatedInfo: 0.0}
	if !engine.ShouldStop(cfg, state) {
		t.Error("ShouldStop should be true when MaxItems reached")
	}
}

func TestShouldStop_PrecisionReached(t *testing.T) {
	// SE(θ) = 1/sqrt(info); info=50 → SE ≈ 0.141 < 0.30 → stop
	cfg := engine.StoppingConfig{MinItems: 5, MaxItems: 50, TargetSE: 0.30}
	state := engine.SessionState{ItemsAnswered: 10, AccumulatedInfo: 50.0}
	if !engine.ShouldStop(cfg, state) {
		t.Error("ShouldStop should be true when SE < TargetSE")
	}
}
