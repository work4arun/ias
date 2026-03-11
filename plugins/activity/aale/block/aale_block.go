// Package block provides the AALE sidebar/dashboard block plugin.
//
// The block renders a compact "Ability Meter" widget showing the student's
// current theta estimate and descriptive level for a course.  Instructors
// see a class-level summary (distribution histogram data).
package block

import (
	"bytes"
	"context"
	"fmt"
	"html/template"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/iassist/lms/plugins"
	"github.com/iassist/lms/plugins/activity/aale/models"
	"github.com/iassist/lms/plugins/activity/aale/repository"
)

// AbilityBlock implements plugins.BlockPlugin.
// It renders a compact ability-meter widget for the course sidebar.
type AbilityBlock struct {
	profileRepo *repository.ProfileRepository
}

// Compile-time interface assertion.
var _ plugins.BlockPlugin = (*AbilityBlock)(nil)

// NewAbilityBlock creates the block with a database connection.
func NewAbilityBlock(db *pgxpool.Pool) *AbilityBlock {
	return &AbilityBlock{
		profileRepo: repository.NewProfileRepository(db),
	}
}

// Meta returns the block's plugin metadata.
func (b *AbilityBlock) Meta() plugins.Metadata {
	return plugins.Metadata{
		Name:        "aale_ability_meter",
		DisplayName: "Ability Meter",
		Description: "Displays the student's current AALE ability estimate (θ) and learning progress for the course.",
		Version:     "1.0.0",
		Author:      "iAssist Core",
		Type:        plugins.PluginTypeBlock,
		Icon:        "icon-chart-line",
	}
}

// Render returns the HTML fragment for the ability meter block.
func (b *AbilityBlock) Render(ctx context.Context, bctx plugins.BlockContext) (string, error) {
	if bctx.UserID == "" || bctx.CourseID == "" {
		return `<div class="aale-block aale-block--empty">No ability data yet.</div>`, nil
	}

	uID, err := uuid.Parse(bctx.UserID)
	if err != nil {
		return "", fmt.Errorf("aale block: invalid user_id: %w", err)
	}
	cID, err := uuid.Parse(bctx.CourseID)
	if err != nil {
		return "", fmt.Errorf("aale block: invalid course_id: %w", err)
	}

	profile, err := b.profileRepo.GetByUserAndCourse(ctx, uID, &cID)
	if err != nil {
		return "", fmt.Errorf("aale block render: %w", err)
	}

	if profile == nil {
		return `<div class="aale-block aale-block--empty">
			<p>Complete an adaptive quiz to see your ability estimate.</p>
		</div>`, nil
	}

	return renderAbilityMeter(profile), nil
}

// ─────────────────────────────────────────────────────────────────────────────
// Template rendering
// ─────────────────────────────────────────────────────────────────────────────

const abilityMeterTmpl = `
<div class="aale-block ability-meter" aria-label="Ability Meter">
  <div class="ability-meter__header">
    <span class="ability-meter__icon">◉</span>
    <h4 class="ability-meter__title">Ability Estimate</h4>
  </div>

  <div class="ability-meter__theta">
    <span class="ability-meter__theta-value">θ = {{printf "%.2f" .Theta}}</span>
    <span class="ability-meter__level ability-meter__level--{{.LevelClass}}">{{.Level}}</span>
  </div>

  {{/* Progress bar: map [-4,+4] → 0-100% */}}
  <div class="ability-meter__bar-wrapper" role="progressbar"
       aria-valuenow="{{printf "%.0f" .BarPercent}}" aria-valuemin="0" aria-valuemax="100">
    <div class="ability-meter__bar" style="width: {{printf "%.1f" .BarPercent}}%"></div>
  </div>

  <div class="ability-meter__meta">
    <span class="ability-meter__percentile">Top {{printf "%.0f" .Percentile}}% of peers</span>
    <span class="ability-meter__items">{{.ItemsAnswered}} items answered</span>
  </div>

  {{if .SENote}}
  <p class="ability-meter__se-note">
    SE = {{printf "%.3f" .ThetaSE}} — {{.SENote}}
  </p>
  {{end}}
</div>`

type abilityMeterData struct {
	Theta         float64
	ThetaSE       float64
	Level         string
	LevelClass    string
	BarPercent    float64
	Percentile    float64
	ItemsAnswered int
	SENote        string
}

func renderAbilityMeter(p *models.StudentAbilityProfile) string {
	level := p.DescriptiveLevel()
	levelClass := map[string]string{
		"Expert":       "expert",
		"Advanced":     "advanced",
		"Proficient":   "proficient",
		"Developing":   "developing",
		"Foundational": "foundational",
	}[level]

	// Map θ ∈ [-4,+4] to 0–100% for the progress bar.
	barPct := (p.Theta + 4.0) / 8.0 * 100
	if barPct < 0 {
		barPct = 0
	}
	if barPct > 100 {
		barPct = 100
	}

	seNote := ""
	switch {
	case p.ThetaSE < 0.30:
		seNote = "High confidence estimate"
	case p.ThetaSE < 0.50:
		seNote = "Moderate confidence — more questions will improve precision"
	default:
		seNote = "Low confidence — complete an adaptive quiz to sharpen your estimate"
	}

	data := abilityMeterData{
		Theta:         p.Theta,
		ThetaSE:       p.ThetaSE,
		Level:         level,
		LevelClass:    levelClass,
		BarPercent:    barPct,
		Percentile:    100 - p.PercentileApprox(),
		ItemsAnswered: p.TotalItemsAnswered,
		SENote:        seNote,
	}

	tmpl, err := template.New("ability_meter").Parse(abilityMeterTmpl)
	if err != nil {
		return fmt.Sprintf(`<div class="aale-block">θ = %.2f (%s)</div>`, p.Theta, level)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Sprintf(`<div class="aale-block">θ = %.2f (%s)</div>`, p.Theta, level)
	}
	return buf.String()
}
