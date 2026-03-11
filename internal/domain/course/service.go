package course

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("course: not found")
var ErrSlugExists = errors.New("course: slug already exists")
var ErrForbidden = errors.New("course: not authorized")

// Repository defines persistence for the course domain.
type Repository interface {
	Create(ctx context.Context, c *Course) error
	GetByID(ctx context.Context, id uuid.UUID) (*Course, error)
	GetBySlug(ctx context.Context, slug string) (*Course, error)
	Update(ctx context.Context, c *Course) error
	Delete(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, filter ListCoursesFilter) (ListCoursesResult, error)
	GetStructure(ctx context.Context, id uuid.UUID) (*CourseWithStructure, error)
	GetSections(ctx context.Context, courseID uuid.UUID) ([]Section, error)
	CreateSection(ctx context.Context, s *Section) error
	UpdateSection(ctx context.Context, id uuid.UUID, title string) error
	DeleteSection(ctx context.Context, id uuid.UUID) error
	CreateActivity(ctx context.Context, a *Activity) error
	DeleteActivity(ctx context.Context, id uuid.UUID) error
	Enroll(ctx context.Context, e *Enrollment) error
	IsEnrolled(ctx context.Context, courseID, userID uuid.UUID) (bool, error)
}

// Service defines business logic for the course domain.
type Service interface {
	Create(ctx context.Context, instructorID uuid.UUID, input CreateCourseInput) (*Course, error)
	GetByID(ctx context.Context, id uuid.UUID) (*Course, error)
	GetBySlug(ctx context.Context, slug string) (*Course, error)
	Update(ctx context.Context, id, callerID uuid.UUID, input UpdateCourseInput) (*Course, error)
	Delete(ctx context.Context, id, callerID uuid.UUID) error
	List(ctx context.Context, filter ListCoursesFilter) (ListCoursesResult, error)
	GetStructure(ctx context.Context, id uuid.UUID) (*CourseWithStructure, error)
	Enroll(ctx context.Context, courseID, userID uuid.UUID) (*Enrollment, error)
	IsEnrolled(ctx context.Context, courseID, userID uuid.UUID) (bool, error)
	CreateSection(ctx context.Context, courseID, callerID uuid.UUID, title string) (*Section, error)
	UpdateSection(ctx context.Context, courseID, sectionID uuid.UUID, title string) error
	DeleteSection(ctx context.Context, courseID, sectionID uuid.UUID) error
	CreateActivity(ctx context.Context, courseID, sectionID uuid.UUID, activityType, title string) (*Activity, error)
	DeleteActivity(ctx context.Context, activityID uuid.UUID) error
}

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) Create(ctx context.Context, instructorID uuid.UUID, input CreateCourseInput) (*Course, error) {
	c := &Course{
		ID:           uuid.New(),
		Title:        input.Title,
		Slug:         generateSlug(input.Title),
		Description:  input.Description,
		ShortDesc:    input.ShortDesc,
		Status:       StatusDraft,
		InstructorID: instructorID,
		Category:     input.Category,
		Tags:         input.Tags,
		StartDate:    input.StartDate,
		EndDate:      input.EndDate,
		MaxStudents:  input.MaxStudents,
		IsPublic:     input.IsPublic,
	}

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *service) GetByID(ctx context.Context, id uuid.UUID) (*Course, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *service) GetBySlug(ctx context.Context, slug string) (*Course, error) {
	return s.repo.GetBySlug(ctx, slug)
}

func (s *service) Update(ctx context.Context, id, callerID uuid.UUID, input UpdateCourseInput) (*Course, error) {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.InstructorID != callerID {
		return nil, ErrForbidden
	}

	if input.Title != nil {
		c.Title = *input.Title
	}
	if input.Description != nil {
		c.Description = *input.Description
	}
	if input.ShortDesc != nil {
		c.ShortDesc = *input.ShortDesc
	}
	if input.Status != nil {
		c.Status = *input.Status
	}
	if input.Category != nil {
		c.Category = *input.Category
	}
	if input.Tags != nil {
		c.Tags = input.Tags
	}
	if input.ThumbnailURL != nil {
		c.ThumbnailURL = input.ThumbnailURL
	}
	if input.IsPublic != nil {
		c.IsPublic = *input.IsPublic
	}

	if err := s.repo.Update(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *service) Delete(ctx context.Context, id, callerID uuid.UUID) error {
	c, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if c.InstructorID != callerID {
		return ErrForbidden
	}
	return s.repo.Delete(ctx, id)
}

func (s *service) List(ctx context.Context, filter ListCoursesFilter) (ListCoursesResult, error) {
	return s.repo.List(ctx, filter)
}

func (s *service) GetStructure(ctx context.Context, id uuid.UUID) (*CourseWithStructure, error) {
	return s.repo.GetStructure(ctx, id)
}

func (s *service) Enroll(ctx context.Context, courseID, userID uuid.UUID) (*Enrollment, error) {
	already, err := s.repo.IsEnrolled(ctx, courseID, userID)
	if err != nil {
		return nil, err
	}
	if already {
		return nil, fmt.Errorf("course: already enrolled")
	}

	e := &Enrollment{
		ID:       uuid.New(),
		CourseID: courseID,
		UserID:   userID,
		Status:   "active",
		Progress: 0,
	}
	if err := s.repo.Enroll(ctx, e); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *service) IsEnrolled(ctx context.Context, courseID, userID uuid.UUID) (bool, error) {
	return s.repo.IsEnrolled(ctx, courseID, userID)
}

func (s *service) CreateSection(ctx context.Context, courseID, callerID uuid.UUID, title string) (*Section, error) {
	c, err := s.repo.GetByID(ctx, courseID)
	if err != nil {
		return nil, err
	}
	if c.InstructorID != callerID {
		return nil, ErrForbidden
	}
	sec := &Section{
		ID:       uuid.New(),
		CourseID: courseID,
		Title:    title,
		Position: 0,
		IsVisible: true,
	}
	if err := s.repo.CreateSection(ctx, sec); err != nil {
		return nil, err
	}
	return sec, nil
}

func (s *service) UpdateSection(ctx context.Context, courseID, sectionID uuid.UUID, title string) error {
	return s.repo.UpdateSection(ctx, sectionID, title)
}

func (s *service) DeleteSection(ctx context.Context, courseID, sectionID uuid.UUID) error {
	return s.repo.DeleteSection(ctx, sectionID)
}

func (s *service) CreateActivity(ctx context.Context, courseID, sectionID uuid.UUID, activityType, title string) (*Activity, error) {
	a := &Activity{
		ID:           uuid.New(),
		CourseID:     courseID,
		SectionID:    &sectionID,
		Title:        title,
		ActivityType: activityType,
		PluginName:   activityType,
		IsVisible:    true,
		Settings:     map[string]interface{}{},
	}
	if err := s.repo.CreateActivity(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

func (s *service) DeleteActivity(ctx context.Context, activityID uuid.UUID) error {
	return s.repo.DeleteActivity(ctx, activityID)
}

// generateSlug converts a title to a URL-safe slug.
func generateSlug(title string) string {
	slug := strings.ToLower(title)
	slug = regexp.MustCompile(`[^a-z0-9\s-]`).ReplaceAllString(slug, "")
	slug = regexp.MustCompile(`\s+`).ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	// Append random suffix to ensure uniqueness
	slug = fmt.Sprintf("%s-%s", slug, uuid.New().String()[:8])
	return slug
}

// pgRepository is the PostgreSQL implementation for courses.
type pgRepository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

func (r *pgRepository) Create(ctx context.Context, c *Course) error {
	const query = `
		INSERT INTO courses
		    (id, title, slug, description, short_desc, status, instructor_id,
		     category, tags, start_date, end_date, max_students, is_public)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING created_at, updated_at`

	return r.pool.QueryRow(ctx, query,
		c.ID, c.Title, c.Slug, c.Description, c.ShortDesc, c.Status,
		c.InstructorID, c.Category, c.Tags, c.StartDate, c.EndDate,
		c.MaxStudents, c.IsPublic,
	).Scan(&c.CreatedAt, &c.UpdatedAt)
}

func (r *pgRepository) GetByID(ctx context.Context, id uuid.UUID) (*Course, error) {
	const query = `
		SELECT id, title, slug, description, short_desc, thumbnail_url,
		       status, instructor_id, category, tags,
		       start_date, end_date, max_students, is_public, created_at, updated_at
		FROM courses WHERE id = $1`

	c := &Course{}
	err := r.pool.QueryRow(ctx, query, id).Scan(
		&c.ID, &c.Title, &c.Slug, &c.Description, &c.ShortDesc, &c.ThumbnailURL,
		&c.Status, &c.InstructorID, &c.Category, &c.Tags,
		&c.StartDate, &c.EndDate, &c.MaxStudents, &c.IsPublic,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (r *pgRepository) GetBySlug(ctx context.Context, slug string) (*Course, error) {
	const query = `
		SELECT id, title, slug, description, short_desc, thumbnail_url,
		       status, instructor_id, category, tags,
		       start_date, end_date, max_students, is_public, created_at, updated_at
		FROM courses WHERE slug = $1`

	c := &Course{}
	err := r.pool.QueryRow(ctx, query, slug).Scan(
		&c.ID, &c.Title, &c.Slug, &c.Description, &c.ShortDesc, &c.ThumbnailURL,
		&c.Status, &c.InstructorID, &c.Category, &c.Tags,
		&c.StartDate, &c.EndDate, &c.MaxStudents, &c.IsPublic,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

func (r *pgRepository) Update(ctx context.Context, c *Course) error {
	const query = `
		UPDATE courses
		SET title=$2, description=$3, short_desc=$4, status=$5,
		    category=$6, tags=$7, thumbnail_url=$8, is_public=$9
		WHERE id=$1 RETURNING updated_at`
	return r.pool.QueryRow(ctx, query,
		c.ID, c.Title, c.Description, c.ShortDesc, c.Status,
		c.Category, c.Tags, c.ThumbnailURL, c.IsPublic,
	).Scan(&c.UpdatedAt)
}

func (r *pgRepository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM courses WHERE id = $1`, id)
	return err
}

func (r *pgRepository) List(ctx context.Context, f ListCoursesFilter) (ListCoursesResult, error) {
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 100 {
		f.PageSize = 20
	}
	const query = `
		SELECT id, title, slug, description, short_desc, thumbnail_url,
		       status, instructor_id, category, tags,
		       start_date, end_date, max_students, is_public, created_at, updated_at
		FROM courses WHERE is_public = TRUE AND status = 'published'
		ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	offset := (f.Page - 1) * f.PageSize
	rows, err := r.pool.Query(ctx, query, f.PageSize, offset)
	if err != nil {
		return ListCoursesResult{}, err
	}
	defer rows.Close()

	courses := make([]Course, 0)
	for rows.Next() {
		c := Course{}
		if err := rows.Scan(
			&c.ID, &c.Title, &c.Slug, &c.Description, &c.ShortDesc, &c.ThumbnailURL,
			&c.Status, &c.InstructorID, &c.Category, &c.Tags,
			&c.StartDate, &c.EndDate, &c.MaxStudents, &c.IsPublic,
			&c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return ListCoursesResult{}, err
		}
		courses = append(courses, c)
	}
	var total int64
	_ = r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM courses WHERE is_public=TRUE AND status='published'`).Scan(&total)
	return ListCoursesResult{Courses: courses, TotalCount: total, Page: f.Page, PageSize: f.PageSize}, nil
}

func (r *pgRepository) GetStructure(ctx context.Context, id uuid.UUID) (*CourseWithStructure, error) {
	c, err := r.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	sections, err := r.GetSections(ctx, id)
	if err != nil {
		return nil, err
	}
	return &CourseWithStructure{Course: *c, Sections: sections}, nil
}

func (r *pgRepository) GetSections(ctx context.Context, courseID uuid.UUID) ([]Section, error) {
	const query = `SELECT id, course_id, title, description, position, is_visible, created_at
	               FROM sections WHERE course_id = $1 ORDER BY position`
	rows, err := r.pool.Query(ctx, query, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sections := make([]Section, 0)
	for rows.Next() {
		s := Section{}
		if err := rows.Scan(&s.ID, &s.CourseID, &s.Title, &s.Description, &s.Position, &s.IsVisible, &s.CreatedAt); err != nil {
			return nil, err
		}
		sections = append(sections, s)
	}
	return sections, nil
}

func (r *pgRepository) CreateSection(ctx context.Context, s *Section) error {
	const query = `INSERT INTO sections (id, course_id, title, description, position)
	               VALUES ($1,$2,$3,$4,$5) RETURNING created_at`
	return r.pool.QueryRow(ctx, query, s.ID, s.CourseID, s.Title, s.Description, s.Position).Scan(&s.CreatedAt)
}

func (r *pgRepository) UpdateSection(ctx context.Context, id uuid.UUID, title string) error {
	_, err := r.pool.Exec(ctx, `UPDATE sections SET title=$2 WHERE id=$1`, id, title)
	return err
}

func (r *pgRepository) DeleteSection(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM sections WHERE id=$1`, id)
	return err
}

func (r *pgRepository) CreateActivity(ctx context.Context, a *Activity) error {
	const query = `INSERT INTO activities
		(id, course_id, section_id, title, activity_type, plugin_name, position, is_visible, max_score, weight, settings)
		VALUES ($1,$2,$3,$4,$5,$6,
			COALESCE((SELECT MAX(position)+1 FROM activities WHERE section_id=$3),1),
			$7,$8,$9,$10)
		RETURNING created_at`
	settingsJSON := []byte("{}")
	return r.pool.QueryRow(ctx, query,
		a.ID, a.CourseID, a.SectionID, a.Title, a.ActivityType, a.PluginName,
		a.IsVisible, a.MaxScore, a.Weight, settingsJSON,
	).Scan(&a.CreatedAt)
}

func (r *pgRepository) DeleteActivity(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `DELETE FROM activities WHERE id=$1`, id)
	return err
}

func (r *pgRepository) Enroll(ctx context.Context, e *Enrollment) error {
	const query = `INSERT INTO enrollments (id, course_id, user_id, status) VALUES ($1,$2,$3,$4) RETURNING enrolled_at`
	return r.pool.QueryRow(ctx, query, e.ID, e.CourseID, e.UserID, e.Status).Scan(&e.EnrolledAt)
}

func (r *pgRepository) IsEnrolled(ctx context.Context, courseID, userID uuid.UUID) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM enrollments WHERE course_id=$1 AND user_id=$2)`,
		courseID, userID,
	).Scan(&exists)
	return exists, err
}
