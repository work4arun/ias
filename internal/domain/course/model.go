package course

import (
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
	StatusArchived  Status = "archived"
)

// Course is the top-level course entity.
type Course struct {
	ID           uuid.UUID  `json:"id"`
	Title        string     `json:"title"`
	Slug         string     `json:"slug"`
	Description  string     `json:"description"`
	ShortDesc    string     `json:"short_desc"`
	ThumbnailURL *string    `json:"thumbnail_url,omitempty"`
	Status       Status     `json:"status"`
	InstructorID uuid.UUID  `json:"instructor_id"`
	Category     string     `json:"category"`
	Tags         []string   `json:"tags"`
	StartDate    *time.Time `json:"start_date,omitempty"`
	EndDate      *time.Time `json:"end_date,omitempty"`
	MaxStudents  *int       `json:"max_students,omitempty"`
	IsPublic     bool       `json:"is_public"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Section groups activities within a course.
type Section struct {
	ID          uuid.UUID    `json:"id"`
	CourseID    uuid.UUID    `json:"course_id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Position    int          `json:"position"`
	IsVisible   bool         `json:"is_visible"`
	Subsections []Subsection `json:"subsections,omitempty"`
	Activities  []Activity   `json:"activities,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
}

// Subsection is a nested grouping within a section.
type Subsection struct {
	ID          uuid.UUID  `json:"id"`
	SectionID   uuid.UUID  `json:"section_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Position    int        `json:"position"`
	IsVisible   bool       `json:"is_visible"`
	Activities  []Activity `json:"activities,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Activity is the leaf node — a specific learning item.
type Activity struct {
	ID           uuid.UUID              `json:"id"`
	CourseID     uuid.UUID              `json:"course_id"`
	SubsectionID *uuid.UUID             `json:"subsection_id,omitempty"`
	SectionID    *uuid.UUID             `json:"section_id,omitempty"`
	Title        string                 `json:"title"`
	ActivityType string                 `json:"activity_type"`
	PluginName   string                 `json:"plugin_name"`
	Position     int                    `json:"position"`
	IsVisible    bool                   `json:"is_visible"`
	OpensAt      *time.Time             `json:"opens_at,omitempty"`
	ClosesAt     *time.Time             `json:"closes_at,omitempty"`
	MaxScore     float64                `json:"max_score"`
	Weight       float64                `json:"weight"`
	Settings     map[string]interface{} `json:"settings"`
	CreatedAt    time.Time              `json:"created_at"`
}

// CourseWithStructure includes the full course tree.
type CourseWithStructure struct {
	Course
	Sections []Section `json:"sections"`
}

// Enrollment records a student's enrollment in a course.
type Enrollment struct {
	ID          uuid.UUID  `json:"id"`
	CourseID    uuid.UUID  `json:"course_id"`
	UserID      uuid.UUID  `json:"user_id"`
	Status      string     `json:"status"`
	EnrolledAt  time.Time  `json:"enrolled_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Progress    float64    `json:"progress"`
}

// --- DTOs ---

type CreateCourseInput struct {
	Title       string     `json:"title"       validate:"required,min=3,max=255"`
	Description string     `json:"description" validate:"omitempty"`
	ShortDesc   string     `json:"short_desc"  validate:"omitempty,max=300"`
	Category    string     `json:"category"    validate:"omitempty"`
	Tags        []string   `json:"tags"`
	StartDate   *time.Time `json:"start_date"`
	EndDate     *time.Time `json:"end_date"`
	MaxStudents *int       `json:"max_students"`
	IsPublic    bool       `json:"is_public"`
}

type UpdateCourseInput struct {
	Title        *string    `json:"title"`
	Description  *string    `json:"description"`
	ShortDesc    *string    `json:"short_desc"`
	Status       *Status    `json:"status"`
	Category     *string    `json:"category"`
	Tags         []string   `json:"tags"`
	ThumbnailURL *string    `json:"thumbnail_url"`
	StartDate    *time.Time `json:"start_date"`
	EndDate      *time.Time `json:"end_date"`
	MaxStudents  *int       `json:"max_students"`
	IsPublic     *bool      `json:"is_public"`
}

type ListCoursesFilter struct {
	Status       *Status
	InstructorID *uuid.UUID
	Search       string
	Category     string
	Tags         []string
	IsPublic     *bool
	Page         int
	PageSize     int
}

type ListCoursesResult struct {
	Courses    []Course `json:"courses"`
	TotalCount int64    `json:"total_count"`
	Page       int      `json:"page"`
	PageSize   int      `json:"page_size"`
}
