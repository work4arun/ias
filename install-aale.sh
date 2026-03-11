#!/usr/bin/env bash
# ═══════════════════════════════════════════════════════════════════════════════
#  install-aale.sh — One-command installer for the AALE plugin
#
#  Usage (from the project root):
#      chmod +x install-aale.sh && ./install-aale.sh
#
#  What this script does:
#    1. Copies the AALE SQL migration → migrations/009_aale_tables.sql
#    2. Creates a QuestionBankPort adapter  (question domain → AALE interface)
#    3. Creates a GradebookPort adapter     (gradebook domain → AALE interface)
#    4. Patches cmd/server/main.go          (adds import + Register call)
#    5. Verifies the Go module compiles     (go build ./...)
#
#  Idempotent: running it twice is safe — each step checks before acting.
# ═══════════════════════════════════════════════════════════════════════════════
set -euo pipefail

# ── Colours ────────────────────────────────────────────────────────────────────
GREEN='\033[0;32m'; YELLOW='\033[1;33m'; RED='\033[0;31m'; NC='\033[0m'
ok()   { echo -e "${GREEN}  ✔ $*${NC}"; }
info() { echo -e "${YELLOW}  → $*${NC}"; }
err()  { echo -e "${RED}  ✘ $*${NC}"; exit 1; }

# ── Project root guard ─────────────────────────────────────────────────────────
[[ -f "go.mod" ]] || err "Run this script from the project root (where go.mod lives)."
MODULE=$(grep '^module' go.mod | awk '{print $2}')
[[ "$MODULE" == "github.com/iassist/lms" ]] || err "Unexpected module name: $MODULE"

echo ""
echo "╔═══════════════════════════════════════════════════╗"
echo "║      AALE Plugin Installer — iAssist LMS          ║"
echo "╚═══════════════════════════════════════════════════╝"
echo ""

# ══════════════════════════════════════════════════════════════════════════════
# STEP 1 — Copy migration
# ══════════════════════════════════════════════════════════════════════════════
info "Step 1/5 — Copying AALE migration to migrations/"

MIGRATION_SRC="plugins/activity/aale/migrations/0001_aale_tables.sql"
MIGRATION_DST="migrations/009_aale_tables.sql"

[[ -f "$MIGRATION_SRC" ]] || err "Migration source not found: $MIGRATION_SRC"

if [[ -f "$MIGRATION_DST" ]]; then
    ok "Migration already present: $MIGRATION_DST (skipped)"
else
    cp "$MIGRATION_SRC" "$MIGRATION_DST"
    ok "Copied → $MIGRATION_DST"
fi

# ══════════════════════════════════════════════════════════════════════════════
# STEP 2 — Create QuestionBank port adapter
# ══════════════════════════════════════════════════════════════════════════════
info "Step 2/5 — Creating QuestionBankPort adapter"

QB_ADAPTER="internal/domain/question/aale_adapter.go"

if [[ -f "$QB_ADAPTER" ]]; then
    ok "QuestionBankPort adapter already exists (skipped)"
else
cat > "$QB_ADAPTER" << 'GOFILE'
package question

// aale_adapter.go — adapts question.Service to the AALE plugin's QuestionBankPort.
//
// The AALE service needs two question-bank capabilities:
//   1. GetCandidatesByActivity — list questions available for an AALE activity.
//   2. GetQuestionType         — return the type string for a single question.
//
// This file satisfies both without creating an import cycle.

import (
	"context"

	"github.com/google/uuid"
	aaleSvc "github.com/iassist/lms/plugins/activity/aale/service"
)

// AALEAdapter wraps question.Service and satisfies aaleSvc.QuestionBankPort.
type AALEAdapter struct {
	svc Service
}

// NewAALEAdapter creates the adapter.
func NewAALEAdapter(svc Service) *AALEAdapter {
	return &AALEAdapter{svc: svc}
}

// GetCandidatesByActivity returns all questions in the category linked to the
// given activity, mapped to AALE QuestionCandidate objects.
//
// The activity ID is treated as a question-bank category ID for now.
// Wire this up differently once activities → categories linking is implemented.
func (a *AALEAdapter) GetCandidatesByActivity(ctx context.Context, activityID uuid.UUID) ([]aaleSvc.QuestionCandidate, error) {
	result, err := a.svc.List(ctx, ListQuestionsFilter{
		CategoryID: &activityID,
	})
	if err != nil {
		return nil, err
	}

	candidates := make([]aaleSvc.QuestionCandidate, 0, len(result.Questions))
	for _, q := range result.Questions {
		diff := "medium"
		if q.DifficultyLevel != "" {
			diff = string(q.DifficultyLevel)
		}
		catID := activityID // fallback when no category is set
		if q.CategoryID != nil {
			catID = *q.CategoryID
		}
		candidates = append(candidates, aaleSvc.QuestionCandidate{
			ID:         q.ID,
			Difficulty: diff,
			CategoryID: catID,
		})
	}
	return candidates, nil
}

// GetQuestionType returns the question type string for a single question.
func (a *AALEAdapter) GetQuestionType(ctx context.Context, questionID uuid.UUID) (string, error) {
	q, err := a.svc.Get(ctx, questionID)
	if err != nil {
		return "", err
	}
	return string(q.QuestionType), nil
}
GOFILE

    ok "Created $QB_ADAPTER"
fi

# ══════════════════════════════════════════════════════════════════════════════
# STEP 3 — Create Gradebook port adapter
# ══════════════════════════════════════════════════════════════════════════════
info "Step 3/5 — Creating GradebookPort adapter"

GB_ADAPTER="internal/domain/gradebook/aale_adapter.go"

if [[ -f "$GB_ADAPTER" ]]; then
    ok "GradebookPort adapter already exists (skipped)"
else
cat > "$GB_ADAPTER" << 'GOFILE'
package gradebook

// aale_adapter.go — adapts gradebook.Service to the AALE plugin's GradebookPort.
//
// When an adaptive session completes, AALE calls UpsertGrade to push the final
// score into the course gradebook automatically.

import (
	"context"

	"github.com/google/uuid"
)

// AALEGradebookAdapter wraps gradebook.Service to satisfy aaleSvc.GradebookPort.
type AALEGradebookAdapter struct {
	svc Service
}

// NewAALEGradebookAdapter creates the adapter.
func NewAALEGradebookAdapter(svc Service) *AALEGradebookAdapter {
	return &AALEGradebookAdapter{svc: svc}
}

// UpsertGrade writes or updates the student's AALE score in the gradebook.
func (a *AALEGradebookAdapter) UpsertGrade(
	ctx context.Context,
	gradeItemID, userID uuid.UUID,
	score, maxScore float64,
	feedback string,
) error {
	_, err := a.svc.UpsertGrade(ctx, UpsertGradeInput{
		GradeItemID: gradeItemID,
		UserID:      userID,
		Score:       score,
		Feedback:    feedback,
		IsPublished: true,
	})
	return err
}
GOFILE

    ok "Created $GB_ADAPTER"
fi

# ══════════════════════════════════════════════════════════════════════════════
# STEP 4 — Patch cmd/server/main.go
# ══════════════════════════════════════════════════════════════════════════════
info "Step 4/5 — Patching cmd/server/main.go"

MAIN="cmd/server/main.go"
[[ -f "$MAIN" ]] || err "$MAIN not found."

# ── 4a: Add imports (guard: only if not already present) ───────────────────
if grep -q '"github.com/iassist/lms/plugins/activity/aale"' "$MAIN"; then
    ok "Import already present (skipped)"
else
    # Insert two lines after the existing activity import line
    sed -i 's|"github.com/iassist/lms/plugins/activity"|"github.com/iassist/lms/plugins/activity"\n\t"github.com/iassist/lms/plugins/activity/aale"\n\taaleSvc "github.com/iassist/lms/plugins/activity/aale/service"|' "$MAIN"
    ok "Added AALE imports to $MAIN"
fi

# ── 4b: Add Register call (guard: only if not already present) ─────────────
if grep -q 'aale.Register(' "$MAIN"; then
    ok "aale.Register() call already present (skipped)"
else
    # Insert AALE registration block after registerCorePlugins(registry, log)
    sed -i 's|registerCorePlugins(registry, log)|registerCorePlugins(registry, log)\n\n\t// ── AALE Plugin ───────────────────────────────────────────────────────────\n\tif err := aale.Register(registry, aaleSvc.Dependencies{\n\t\tDB:           db.Pool,\n\t\tQuestionBank: questiondom.NewAALEAdapter(questionSvc),\n\t\tGradebook:    gradedom.NewAALEGradebookAdapter(gradeSvc),\n\t\tLogger:       log,\n\t}); err != nil {\n\t\tlog.Fatal("failed to register AALE plugin", zap.Error(err))\n\t}|' "$MAIN"
    ok "Added aale.Register() to $MAIN"
fi

# ── 4c: Mount AALE REST routes (guard: only if not already present) ─────────
if grep -q '/plugins/aale' "$MAIN"; then
    ok "AALE route mount already present (skipped)"
else
    # Insert after the /api/v1/health endpoint (before the closing of the route group)
    sed -i 's|// ── Health (public) ──────────────────────────────────────────────────────|// ── AALE Plugin API ──────────────────────────────────────────────────────────\n\t\/\/ Mounted under \/plugins\/aale\/ — serves the CAT session, next-item, and respond endpoints.\n\tif aalePlugin, err := registry.GetActivity("aale"); err == nil {\n\t\tr.Mount("\/plugins\/aale", aalePlugin.Routes())\n\t}\n\n\t// ── Health (public) ──────────────────────────────────────────────────────|' "$MAIN"
    ok "Mounted /plugins/aale route in $MAIN"
fi

# ══════════════════════════════════════════════════════════════════════════════
# STEP 5 — Build verification
# ══════════════════════════════════════════════════════════════════════════════
info "Step 5/5 — Verifying build (go build ./...)"

if command -v go &>/dev/null; then
    if go build ./... 2>&1; then
        ok "Build succeeded ✔"
    else
        echo ""
        echo -e "${RED}Build failed. Check errors above.${NC}"
        echo "The file changes have been applied — fix any errors then re-run:"
        echo "  go build ./..."
        exit 1
    fi
else
    echo -e "${YELLOW}  ⚠  'go' not found in PATH — skipping build check.${NC}"
    echo "     Run manually: go build ./..."
fi

# ══════════════════════════════════════════════════════════════════════════════
# Done
# ══════════════════════════════════════════════════════════════════════════════
echo ""
echo "╔═══════════════════════════════════════════════════════════════╗"
echo "║  AALE plugin installed successfully!                          ║"
echo "╠═══════════════════════════════════════════════════════════════╣"
echo "║                                                               ║"
echo "║  Files created / modified:                                    ║"
echo "║    migrations/009_aale_tables.sql     (DB migration)          ║"
echo "║    internal/domain/question/          aale_adapter.go         ║"
echo "║    internal/domain/gradebook/         aale_adapter.go         ║"
echo "║    cmd/server/main.go                 (patched)               ║"
echo "║                                                               ║"
echo "║  Next steps:                                                  ║"
echo "║    1.  docker compose up -d db        start PostgreSQL        ║"
echo "║    2.  go run ./cmd/server            migrations run on boot  ║"
echo "║    3.  The AALE activity type now appears in the LMS UI       ║"
echo "║                                                               ║"
echo "║  API endpoints now live at:                                   ║"
echo "║    GET  /plugins/aale/session                                 ║"
echo "║    GET  /plugins/aale/next                                    ║"
echo "║    POST /plugins/aale/respond                                 ║"
echo "║    GET  /plugins/aale/session/summary                         ║"
echo "╚═══════════════════════════════════════════════════════════════╝"
echo ""
