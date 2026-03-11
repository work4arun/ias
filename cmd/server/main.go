package main

import (
	"github.com/iassist/lms/pkg/render"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"go.uber.org/zap"

	"github.com/iassist/lms/internal/auth"
	"github.com/iassist/lms/internal/config"
	"github.com/iassist/lms/internal/database"
	coursedom "github.com/iassist/lms/internal/domain/course"
	gradedom "github.com/iassist/lms/internal/domain/gradebook"
	questiondom "github.com/iassist/lms/internal/domain/question"
	quizdom "github.com/iassist/lms/internal/domain/quiz"
	sandboxdom "github.com/iassist/lms/internal/domain/sandbox"
	"github.com/iassist/lms/internal/domain/user"
	"github.com/iassist/lms/internal/middleware"
	"github.com/iassist/lms/plugins"
	"github.com/iassist/lms/plugins/activity"
	"github.com/iassist/lms/plugins/activity/aale"
	aaleSvc "github.com/iassist/lms/plugins/activity/aale/service"
)

func main() {
	// ── Logger ─────────────────────────────────────────────────────────────────
	log, err := zap.NewDevelopment()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create logger: %v\n", err)
		os.Exit(1)
	}
	defer log.Sync()

	// ── Config ─────────────────────────────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		log.Fatal("failed to load config", zap.Error(err))
	}

	log.Info("starting iAssist LMS",
		zap.String("version", cfg.App.Version),
		zap.String("env", cfg.App.Environment),
		zap.String("addr", cfg.Server.Addr()),
	)

	// ── Database ───────────────────────────────────────────────────────────────
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	db, err := database.Connect(ctx, &cfg.Database)
	if err != nil {
		log.Fatal("failed to connect to database", zap.Error(err))
	}
	defer db.Close()
	log.Info("connected to PostgreSQL")

	// ── Migrations ─────────────────────────────────────────────────────────────
	if err := runMigrations(db, log); err != nil {
		log.Fatal("migration failed", zap.Error(err))
	}

	// ── Templates ──────────────────────────────────────────────────────────────
	tmpl, err := loadTemplates()
	if err != nil {
		log.Fatal("failed to parse templates", zap.Error(err))
	}

	// ── Plugin Registry ────────────────────────────────────────────────────────
	registry := plugins.NewRegistry()
	registerCorePlugins(registry, log)

	// ── Domain Services ────────────────────────────────────────────────────────
	userRepo := user.NewRepository(db.Pool)
	userSvc := user.NewService(userRepo, cfg.Auth.BcryptCost)
	userHandler := user.NewHandler(userSvc)

	jwtSvc := auth.NewJWTService(cfg.Auth.JWTSecret, cfg.Auth.JWTExpiry, cfg.Auth.RefreshTokenExpiry)
	// userLoaderAdapter adapts user.Repository → auth.UserLoader (breaks import cycle)
	authSvc := auth.NewService(&userLoaderAdapter{repo: userRepo}, jwtSvc)
	// userRegistrarAdapter adapts user.Service → auth.UserRegistrar (breaks import cycle)
	authHandler := auth.NewHandler(authSvc, &userRegistrarAdapter{svc: userSvc}, tmpl)

	questionRepo := questiondom.NewRepository(db.Pool)
	questionSvc  := questiondom.NewService(questionRepo)
	questionHandler := questiondom.NewHandler(questionSvc, tmpl)

	quizRepo := quizdom.NewRepository(db.Pool)
	quizSvc  := quizdom.NewService(quizRepo, questionRepo)
	quizHandler := quizdom.NewHandler(quizSvc, questionSvc, tmpl)

	courseRepo := coursedom.NewRepository(db.Pool)
	courseSvc  := coursedom.NewService(courseRepo)
	courseHandler := coursedom.NewHandler(courseSvc, quizSvc, registry, tmpl)

	gradeRepo    := gradedom.NewRepository(db.Pool)
	gradeSvc     := gradedom.NewService(gradeRepo)
	gradeHandler := gradedom.NewHandler(gradeSvc, tmpl)

	sandboxRepo     := sandboxdom.NewRepository(db.Pool)
	sandboxExecutor := sandboxdom.NewProcessExecutor("")
	sandboxSvc      := sandboxdom.NewService(sandboxRepo, sandboxExecutor)
	sandboxHandler  := sandboxdom.NewHandler(sandboxSvc, tmpl)

	// ── AALE Plugin ───────────────────────────────────────────────────────────
	if err := aale.Register(registry, aaleSvc.Dependencies{
		DB:           db.Pool,
		QuestionBank: questiondom.NewAALEAdapter(questionSvc),
		Gradebook:    gradedom.NewAALEGradebookAdapter(gradeSvc),
		Logger:       log,
	}); err != nil {
		log.Fatal("failed to register AALE plugin", zap.Error(err))
	}

	// ── Router ─────────────────────────────────────────────────────────────────
	r := buildRouter(cfg, log, jwtSvc, authHandler, userSvc, userHandler, courseHandler, questionHandler, quizHandler, gradeHandler, sandboxHandler, registry, tmpl)


	// ── HTTP Server ────────────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         cfg.Server.Addr(),
		Handler:      r,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
		IdleTimeout:  cfg.Server.IdleTimeout,
	}

	// ── Graceful shutdown ──────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Info("server listening", zap.String("addr", cfg.Server.Addr()))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("server error", zap.Error(err))
		}
	}()

	<-quit
	log.Info("shutting down server...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", zap.Error(err))
	}
	log.Info("server stopped cleanly")
}

// buildRouter wires all routes.
func buildRouter(
	cfg *config.Config,
	log *zap.Logger,
	jwtSvc *auth.JWTService,
	authH *auth.Handler,
	userSvc user.Service,
	userH *user.Handler,
	courseH *coursedom.Handler,
	questionH *questiondom.Handler,
	quizH *quizdom.Handler,
	gradeH *gradedom.Handler,
	sandboxH *sandboxdom.Handler,
	registry *plugins.Registry,
	tmpl render.Template,
) *chi.Mux {
	r := chi.NewRouter()

	// ── Global middleware ──────────────────────────────────────────────────────
	r.Use(chimw.RealIP)
	r.Use(chimw.RequestID)
	r.Use(middleware.Logger(log))
	r.Use(middleware.Recoverer(log))
	r.Use(chimw.Compress(5))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
	}))

	// ── Static assets ──────────────────────────────────────────────────────────
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.Dir("web/static"))))

	// ── UI Routes (public) ─────────────────────────────────────────────────────
	r.Get("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
	})
	r.Get("/login", authH.ShowLogin)
	r.Post("/login", authH.HandleLogin)
	r.Get("/register", authH.ShowRegister)
	r.Post("/register", authH.HandleRegister)
	r.Post("/logout", authH.HandleLogout)
	r.Get("/logout", authH.HandleLogout)

	// ── UI Routes (authenticated) ──────────────────────────────────────────────
	r.Group(func(r chi.Router) {
		r.Use(middleware.Authenticate(jwtSvc))

		r.Get("/dashboard", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			greeting := timeGreeting()
			data := map[string]any{
				"PageName":  "dashboard",
				"PageTitle": "Dashboard",
				"Greeting":  greeting,
				"User": map[string]any{
					"FullName": claims.Username,
					"Email":    claims.Email,
					"Role":     string(claims.Role),
				},
				"Stats": map[string]any{
					"EnrolledCourses": 0,
					"DueSoon":         0,
					"Completed":       0,
					"AvgGrade":        0,
				},
			}
			if err := tmpl.ExecuteTemplate(w, "dashboard.html", data); err != nil {
				http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
			}
		})

		// ── Calendar ────────────────────────────────────────────────────────────
		r.Get("/calendar", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			data := map[string]any{
				"PageName":  "calendar",
				"PageTitle": "Calendar",
				"User": map[string]any{
					"FullName": claims.Username,
					"Email":    claims.Email,
					"Role":     string(claims.Role),
				},
			}
			if err := tmpl.ExecuteTemplate(w, "calendar.html", data); err != nil {
				http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
			}
		})

		// ── Course UI routes ────────────────────────────────────────────────────
		r.Get("/courses", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			data := map[string]any{
				"PageName":  "courses",
				"PageTitle": "Courses",
				"User": map[string]any{
					"FullName": claims.Username,
					"Email":    claims.Email,
					"Role":     string(claims.Role),
				},
				"Categories": []string{"Programming", "Data Science", "Design", "Business", "Mathematics"},
			}
			if err := tmpl.ExecuteTemplate(w, "courses.html", data); err != nil {
				http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
			}
		})
		r.Get("/courses/{slug}", courseH.ShowCourseDetail)
		r.Post("/courses/{id}/enroll", courseH.PartialEnroll)

		// HTMX partials for catalogue
		r.Get("/partials/courses-list", courseH.PartialCoursesList)
		r.Get("/partials/my-courses", func(w http.ResponseWriter, r *http.Request) {
			_ = tmpl.ExecuteTemplate(w, "partials/my_courses.html", map[string]any{"Courses": nil})
		})
		r.Get("/partials/upcoming-deadlines", func(w http.ResponseWriter, r *http.Request) {
			_ = tmpl.ExecuteTemplate(w, "partials/upcoming_deadlines.html", map[string]any{"Deadlines": nil})
		})
		r.Get("/partials/announcements", func(w http.ResponseWriter, r *http.Request) {
			_ = tmpl.ExecuteTemplate(w, "partials/announcements.html", map[string]any{"Announcements": nil})
		})

		// ── Instructor routes ────────────────────────────────────────────────────
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireInstructor)

			r.Get("/instructor/courses", func(w http.ResponseWriter, r *http.Request) {
				claims := middleware.ClaimsFromContext(r.Context())
				data := map[string]any{
					"PageName":  "manage-courses",
					"PageTitle": "My Courses",
					"User": map[string]any{
						"FullName": claims.Username,
						"Email":    claims.Email,
						"Role":     string(claims.Role),
					},
					"ActiveTab":    "all",
					"Tabs":         []string{"all", "draft", "published", "archived"},
					"StatusCounts": []map[string]any{{"Label": "Total", "Count": 0}, {"Label": "Published", "Count": 0}, {"Label": "Draft", "Count": 0}},
				}
				_ = tmpl.ExecuteTemplate(w, "instructor_courses.html", data)
			})
			r.Get("/instructor/courses/new", courseH.ShowCreateCourse)
			r.Post("/instructor/courses/new", courseH.HandleCreateCourse)
			r.Get("/instructor/courses/{id}/edit", courseH.ShowEditCourse)
			r.Post("/instructor/courses/{id}", courseH.HandleUpdateCourse)
			r.Patch("/instructor/courses/{id}", courseH.HandleUpdateCourse)
			r.Post("/instructor/courses/{id}/publish", courseH.HandlePublishCourse)
			r.Post("/instructor/courses/{id}/sections", courseH.PartialAddSection)
			r.Patch("/instructor/courses/{id}/sections/{sectionID}", courseH.PartialUpdateSection)
			r.Delete("/instructor/courses/{id}/sections/{sectionID}", courseH.PartialDeleteSection)
			r.Post("/instructor/courses/{id}/sections/{sectionID}/activities", courseH.PartialAddActivity)
			r.Delete("/instructor/courses/{id}/activities/{activityID}", courseH.PartialDeleteActivity)

			// Inline "Add Section" form — returns a small HTML snippet for HTMX swap
			r.Get("/instructor/courses/{id}/sections/new-form", func(w http.ResponseWriter, r *http.Request) {
				courseID := chi.URLParam(r, "id")
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, `<form hx-post="/instructor/courses/%s/sections"
					hx-target="#sections-list"
					hx-swap="beforeend"
					hx-on::after-request="this.reset(); document.getElementById('add-section-form').innerHTML=''; document.getElementById('empty-sections') && (document.getElementById('empty-sections').remove())"
					class="flex gap-2 pb-4">
					<input type="text" name="title" placeholder="Section title" required autofocus
					       class="flex-1 px-3 py-2 text-sm border border-surface-border rounded-xl
					              focus:outline-none focus:ring-2 focus:ring-brand-500/30 focus:border-brand-500">
					<button type="submit"
					        class="px-4 py-2 bg-brand-600 hover:bg-brand-700 text-white text-sm font-semibold rounded-xl transition-colors">
					    Add
					</button>
					<button type="button"
					        onclick="document.getElementById('add-section-form').innerHTML=''"
					        class="px-3 py-2 border border-surface-border text-slate-500 text-sm rounded-xl hover:bg-slate-50">
					    Cancel
					</button>
				</form>`, courseID)
			})

			r.Get("/instructor/courses/{id}/sections/{sectionID}/activities/new-form", courseH.PartialAddActivityForm)

			// ── Question Bank UI routes ──────────────────────────────────────────
			r.Get("/instructor/question-bank", questionH.ShowQuestionBank)
			r.Get("/instructor/question-bank/new", questionH.ShowCreateQuestion)
			r.Post("/instructor/question-bank/new", questionH.HandleCreateQuestion)
			r.Get("/instructor/question-bank/{id}/edit", questionH.ShowEditQuestion)
			r.Get("/instructor/question-bank/type-form/{type}", questionH.PartialQuestionTypeForm)
			r.Get("/instructor/question-bank/categories/new-form", func(w http.ResponseWriter, r *http.Request) {
				_ = tmpl.ExecuteTemplate(w, "partials/category_new_form.html", nil)
			})
		})

		// HTMX partial: questions list (instructor, within authenticated group)
		r.Get("/partials/questions-list", questionH.PartialQuestionsList)

		// HTMX partial: instructor courses table (tab-filtered, returns table fragment only)
		r.Get("/partials/instructor-courses-table", courseH.PartialInstructorCoursesList)

		// ── Quiz UI routes (instructor) ──────────────────────────────────────────
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireInstructor)
			r.Get("/instructor/quizzes", quizH.ShowQuizList)
			r.Get("/instructor/quizzes/new", quizH.ShowCreateQuiz)
			r.Post("/instructor/quizzes/new", quizH.HandleCreateQuiz)
			r.Get("/instructor/quizzes/{id}/edit", quizH.ShowEditQuiz)
			r.Post("/instructor/quizzes/{id}", quizH.HandleUpdateQuiz)
			r.Post("/instructor/quizzes/{id}/publish", quizH.HandlePublishQuiz)
			r.Get("/instructor/quizzes/{id}/attempts", quizH.ShowInstructorAttempts)

			// Quiz question management (HTMX)
			r.Get("/instructor/quizzes/{id}/questions/add", quizH.PartialAddQuestion)
			r.Delete("/instructor/quizzes/{id}/questions/{qid}", quizH.PartialRemoveQuestion)
			r.Post("/instructor/quizzes/{id}/reorder", quizH.PartialReorderQuestions)
		})

		// ── Quiz student routes ───────────────────────────────────────────────────
		r.Get("/quiz/{id}/take", quizH.ShowQuizTake)
		r.Post("/quiz/{attemptID}/submit", quizH.HandleSubmitAttempt)
		r.Post("/quiz/{attemptID}/response", quizH.HandleSaveResponse)
		r.Get("/quiz/{attemptID}/results", quizH.ShowQuizResults)

		// ── Gradebook (student) ───────────────────────────────────────────────────
		r.Get("/gradebook", gradeH.ShowStudentGradebook)
		r.Get("/assignments/{id}", gradeH.ShowAssignment)
		r.Post("/assignments/{id}/submit", gradeH.HandleSubmitAssignment)

		// ── Gradebook (instructor) ────────────────────────────────────────────────
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireInstructor)

			r.Get("/instructor/gradebook/{courseID}", gradeH.ShowInstructorGradebook)
			r.Get("/instructor/gradebook/{courseID}/items/new", func(w http.ResponseWriter, r *http.Request) {
				claims := middleware.ClaimsFromContext(r.Context())
				courseID := chi.URLParam(r, "courseID")
				data := map[string]any{
					"PageName":  "gradebook",
					"PageTitle": "New Grade Item",
					"CourseID":  courseID,
					"User": map[string]any{
						"FullName": claims.Username,
						"Email":    claims.Email,
						"Role":     string(claims.Role),
					},
				}
				_ = tmpl.ExecuteTemplate(w, "grade_item_new.html", data)
			})
			r.Post("/instructor/gradebook/{courseID}/items/new", gradeH.HandleCreateGradeItem)

			r.Get("/instructor/grade-items/{id}", gradeH.ShowGradeItemManage)
			r.Post("/instructor/grade-items/{id}", gradeH.HandleUpdateGradeItem)
			r.Post("/instructor/grade-items/{id}/publish", gradeH.HandlePublishGrades)
			r.Post("/instructor/grade-items/{id}/publish-grades", gradeH.HandlePublishGrades)
			r.Post("/instructor/grade-items/{id}/grade", gradeH.HandleGradeStudent)

			r.Post("/instructor/submissions/{subID}/grade", gradeH.HandleGradeSubmission)
		})

		// ── Coding Sandbox ────────────────────────────────────────────────────────
		r.Get("/coding-lab", sandboxH.ShowCodingLab)
		r.Get("/coding/problem/{questionID}", sandboxH.ShowCodingProblem)
		r.Get("/coding/submissions", sandboxH.ShowMySubmissions)
		r.Get("/coding/submissions/{id}", sandboxH.HandleGetSubmission)

		// HTMX actions (no auth tier separation — service layer enforces ownership)
		r.Post("/coding/run", sandboxH.HandleRunCode)
		r.Post("/coding/submit", sandboxH.HandleSubmitCode)

		// ── Profile & Settings ────────────────────────────────────────────────────
		r.Get("/profile", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			u, _ := userSvc.GetByID(r.Context(), claims.UserID)
			data := map[string]any{
				"PageName":  "profile",
				"PageTitle": "My Profile",
				"User": map[string]any{
					"FullName": claims.Username,
					"Email":    claims.Email,
					"Role":     string(claims.Role),
				},
				"Profile": u,
			}
			_ = tmpl.ExecuteTemplate(w, "profile.html", data)
		})

		r.Post("/profile", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			fullName := r.FormValue("full_name")
			bio := r.FormValue("bio")
			input := user.UpdateUserInput{FullName: &fullName, Bio: &bio}
			if _, err := userSvc.Update(r.Context(), claims.UserID, input); err != nil {
				w.Header().Set("HX-Trigger", `{"showToast":{"message":"Update failed","type":"error"}}`)
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("HX-Trigger", `{"showToast":{"message":"Profile updated successfully","type":"success"}}`)
			w.WriteHeader(http.StatusOK)
		})

		r.Post("/profile/password", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			input := user.ChangePasswordInput{
				CurrentPassword: r.FormValue("current_password"),
				NewPassword:     r.FormValue("new_password"),
			}
			if err := userSvc.ChangePassword(r.Context(), claims.UserID, input); err != nil {
				w.Header().Set("HX-Trigger", `{"showToast":{"message":"Password change failed","type":"error"}}`)
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("HX-Trigger", `{"showToast":{"message":"Password updated successfully","type":"success"}}`)
			w.WriteHeader(http.StatusOK)
		})

		r.Get("/settings", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/profile", http.StatusSeeOther)
		})

		// ── Notifications ─────────────────────────────────────────────────────────
		r.Get("/partials/notifications", func(w http.ResponseWriter, r *http.Request) {
			claims := middleware.ClaimsFromContext(r.Context())
			data := map[string]any{
				"User": map[string]any{
					"FullName": claims.Username,
					"Email":    claims.Email,
				},
				"Notifications": nil,
			}
			_ = tmpl.ExecuteTemplate(w, "partials/notifications.html", data)
		})

		r.Post("/notifications/mark-all-read", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		// ── Admin UI routes ───────────────────────────────────────────────────────
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAdmin)

			r.Get("/admin/users", func(w http.ResponseWriter, r *http.Request) {
				claims := middleware.ClaimsFromContext(r.Context())
				result, _ := userSvc.List(r.Context(), user.ListUsersFilter{})
				counts := map[string]int{"admin": 0, "instructor": 0, "student": 0}
				for _, u := range result.Users {
					counts[string(u.Role)]++
				}
				data := map[string]any{
					"PageName":  "admin-users",
					"PageTitle": "User Management",
					"User": map[string]any{
						"FullName": claims.Username,
						"Email":    claims.Email,
						"Role":     string(claims.Role),
					},
					"Stats": []map[string]any{
						{"Label": "Total Users", "Count": len(result.Users)},
						{"Label": "Admins", "Count": counts["admin"]},
						{"Label": "Instructors", "Count": counts["instructor"]},
						{"Label": "Students", "Count": counts["student"]},
					},
				}
				if err := tmpl.ExecuteTemplate(w, "admin_users.html", data); err != nil {
					http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
				}
			})

			r.Get("/partials/admin-users-table", func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				filter := user.ListUsersFilter{Search: q.Get("q")}
				if roleStr := q.Get("role-filter"); roleStr != "" {
					role := user.Role(roleStr)
					filter.Role = &role
				}
				result, _ := userSvc.List(r.Context(), filter)
				_ = tmpl.ExecuteTemplate(w, "partials/admin_users_table.html", map[string]any{
					"Users": result.Users,
				})
			})

			r.Post("/admin/users/create", func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					http.Error(w, "bad request", http.StatusBadRequest)
					return
				}
				_, err := userSvc.Create(r.Context(), user.CreateUserInput{
					FullName: r.FormValue("full_name"),
					Email:    r.FormValue("email"),
					Username: r.FormValue("username"),
					Password: r.FormValue("password"),
					Role:     user.Role(r.FormValue("role")),
				})
				if err != nil {
					http.Error(w, "failed to create user: "+err.Error(), http.StatusInternalServerError)
					return
				}
				http.Redirect(w, r, "/admin/users", http.StatusSeeOther)
			})

			r.Get("/admin/plugins", func(w http.ResponseWriter, r *http.Request) {
				claims := middleware.ClaimsFromContext(r.Context())
				data := map[string]any{
					"PageName":  "admin-plugins",
					"PageTitle": "Plugin Management",
					"User": map[string]any{
						"FullName": claims.Username,
						"Email":    claims.Email,
						"Role":     string(claims.Role),
					},
				}
				if err := tmpl.ExecuteTemplate(w, "admin_plugins.html", data); err != nil {
					http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
				}
			})
		})
	})

	// ── REST API v1 ────────────────────────────────────────────────────────────
	r.Route("/api/v1", func(r chi.Router) {

		// Public auth endpoints
		r.Post("/auth/login", authH.APILogin)
		r.Post("/auth/register", authH.APIRegister)
		r.Post("/auth/refresh", authH.APIRefreshToken)

		// Protected API
		r.Group(func(r chi.Router) {
			r.Use(middleware.Authenticate(jwtSvc))

			// Auth
			r.Post("/auth/logout", authH.APILogout)

			// Users (self)
			r.Get("/users/me", userH.GetMe)
			r.Patch("/users/me", userH.UpdateMe)
			r.Post("/users/me/password", userH.ChangePassword)

			// Admin — users
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequireAdmin)
				r.Get("/admin/users", userH.ListUsers)
				r.Get("/admin/users/{id}", userH.GetUser)
				r.Delete("/admin/users/{id}", userH.DeleteUser)
			})

			// Questions
			r.Get("/questions", questionH.APIListQuestions)
			r.Post("/questions", questionH.APICreateQuestion)
			r.Get("/questions/{id}", questionH.APIGetQuestion)
			r.Patch("/questions/{id}", questionH.APIUpdateQuestion)
			r.Delete("/questions/{id}", questionH.APIDeleteQuestion)
			r.Post("/questions/{id}/version", questionH.APICreateVersion)

			// Question categories
			r.Get("/question-categories", questionH.APIListCategories)
			r.Post("/question-categories", questionH.APICreateCategory)

			// Sandbox / code execution
			r.Post("/sandbox/run", sandboxH.APIRun)
			r.Post("/sandbox/submit", sandboxH.APISubmit)
			r.Get("/sandbox/submissions", sandboxH.APIListSubmissions)
			r.Get("/sandbox/submissions/{id}", sandboxH.APIGetSubmission)
			r.Get("/sandbox/languages", sandboxH.APILanguages)

			// Grade items & gradebook
			r.Get("/grade-items", gradeH.APIListGradeItems)
			r.Post("/grade-items", gradeH.APICreateGradeItem)
			r.Patch("/grade-items/{id}", gradeH.APIUpdateGradeItem)
			r.Delete("/grade-items/{id}", gradeH.APIDeleteGradeItem)
			r.Post("/grade-items/{id}/grade", gradeH.APIGradeStudent)
			r.Post("/grade-items/{id}/submissions", gradeH.APISumbitAssignment)
			r.Get("/grade-items/{id}/submissions", gradeH.APIListSubmissions)
			r.Get("/gradebook", gradeH.APIGetStudentGradebook)
			r.Get("/gradebook/{courseID}/instructor", gradeH.APIGetInstructorGradebook)

			// Quizzes
			r.Get("/quizzes", quizH.APIListQuizzes)
			r.Post("/quizzes", quizH.APICreateQuiz)
			r.Get("/quizzes/{id}", quizH.APIGetQuiz)
			r.Patch("/quizzes/{id}", quizH.APIUpdateQuiz)
			r.Delete("/quizzes/{id}", quizH.APIDeleteQuiz)
			r.Post("/quizzes/{id}/questions", quizH.APIAddQuestion)
			r.Delete("/quizzes/{id}/questions/{qid}", quizH.APIRemoveQuestion)
			r.Post("/quizzes/{id}/attempts", quizH.APIStartAttempt)
			r.Get("/quizzes/{id}/attempts", quizH.APIListAttempts)
			r.Get("/attempts/{attemptID}", quizH.APIGetAttempt)
			r.Post("/attempts/{attemptID}/responses", quizH.APISaveResponse)
			r.Post("/attempts/{attemptID}/submit", quizH.APISubmitAttempt)

			// Search (returns partials/search_results.html for HTMX topbar)
			r.Get("/search", func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query().Get("q")
				data := map[string]any{
					"Query":   q,
					"Results": nil,
				}
				_ = tmpl.ExecuteTemplate(w, "partials/search_results.html", data)
			})

			// Health
			r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, `{"status":"ok","service":"iassist-lms"}`)
			})
		})
	})

	// ── AALE Plugin API ──────────────────────────────────────────────────────────
	// Mounted under /plugins/aale/ — serves the CAT session, next-item, and respond endpoints.
	if aalePlugin, err := registry.GetActivity("aale"); err == nil {
		r.Mount("/plugins/aale", aalePlugin.Routes())
	}

	// ── Health (public) ────────────────────────────────────────────────────────
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok"}`)
	})

	// ── Custom error pages ─────────────────────────────────────────────────────
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = tmpl.ExecuteTemplate(w, "404.html", map[string]any{
			"PageTitle": "Page Not Found",
			"User":      map[string]any{"FullName": "", "Email": ""},
		})
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = tmpl.ExecuteTemplate(w, "404.html", map[string]any{
			"PageTitle": "Method Not Allowed",
			"User":      map[string]any{"FullName": "", "Email": ""},
		})
	})

	return r
}

type TemplateRegistry struct {
	templates map[string]*template.Template
}

func (t *TemplateRegistry) ExecuteTemplate(w io.Writer, name string, data any) error {
	tmpl, ok := t.templates[name]
	if !ok {
		// Fallback: try to find the template in any of the collections
		for _, tcoll := range t.templates {
			if tcoll.Lookup(name) != nil {
				return tcoll.ExecuteTemplate(w, name, data)
			}
		}
		return fmt.Errorf("template not found: %s", name)
	}
	return tmpl.ExecuteTemplate(w, name, data)
}

// loadTemplates parses all HTML templates recursively, preventing namespace collisions.
func loadTemplates() (render.Template, error) {
	funcMap := template.FuncMap{
		"sequence": func(n int) []int {
			s := make([]int, n)
			for i := range s { s[i] = i }
			return s
		},
		"add":   func(a, b int) int { return a + b },
		"sub":   func(a, b int) int { return a - b },
		"title": func(s string) string {
			if s == "" { return s }
			return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
		},
		"lower": strings.ToLower,
		"upper": strings.ToUpper,
		"join":  strings.Join,
		"div": func(a, b int) int {
			if b == 0 { return 0 }
			return a / b
		},
		"mod": func(a, b int) int {
			if b == 0 { return 0 }
			return a % b
		},
		"slice": func(s string, start, end int) string {
			if end > len(s) { end = len(s) }
			return s[start:end]
		},
		"deref": func(v *float64) float64 {
			if v == nil { return 0 }
			return *v
		},
		"mul": func(a, b float64) float64 { return a * b },
		"dict": func(values ...interface{}) (map[string]interface{}, error) {
			if len(values)%2 != 0 { return nil, errors.New("invalid dict call") }
			dict := make(map[string]interface{}, len(values)/2)
			for i := 0; i < len(values); i += 2 {
				key, ok := values[i].(string)
				if !ok { return nil, errors.New("dict keys must be strings") }
				dict[key] = values[i+1]
			}
			return dict, nil
		},
	}

	registry := &TemplateRegistry{
		templates: make(map[string]*template.Template),
	}

	root := filepath.Join("web", "templates")
	
	// 1. Gather all templates to build a base collection
	var sharedFiles []string
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".html") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if strings.HasPrefix(rel, "layouts/") || strings.HasPrefix(rel, "partials/") {
			sharedFiles = append(sharedFiles, path)
		}
		return nil
	})

	base := template.New("").Funcs(funcMap)
	for _, f := range sharedFiles {
		rel, _ := filepath.Rel(root, f)
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		_, err = base.New(rel).Parse(string(b))
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", rel, err)
		}
		// Also add a version without path for backward compatibility in {{template}} calls
		_, _ = base.New(filepath.Base(f)).Parse(string(b))
	}

	// 2. For each page, clone base and parse the page
	pages, _ := filepath.Glob(filepath.Join(root, "pages", "*.html"))
	for _, page := range pages {
		rel, _ := filepath.Rel(root, page)
		name := filepath.Base(page)
		
		clone, err := base.Clone()
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(page)
		if err != nil {
			return nil, err
		}
		_, err = clone.New(rel).Parse(string(b))
		if err != nil {
			return nil, err
		}
		_, err = clone.New(name).Parse(string(b))
		if err != nil {
			return nil, err
		}
		
		registry.templates[name] = clone
		registry.templates[rel] = clone
	}

	// 3. Add shared templates to registry themselves so they can be executed directly
	for _, f := range sharedFiles {
		rel, _ := filepath.Rel(root, f)
		baseName := filepath.Base(f)
		registry.templates[rel] = base
		registry.templates[baseName] = base
	}

	return registry, nil
}

func collectTemplates(root string) []string {
	var files []string
	patterns := []string{
		filepath.Join(root, "layouts", "*.html"),
		filepath.Join(root, "partials", "*.html"),
		filepath.Join(root, "pages", "*.html"),
	}
	for _, p := range patterns {
		matched, _ := filepath.Glob(p)
		files = append(files, matched...)
	}
	return files
}

// runMigrations applies pending goose migrations using the stdlib database/sql driver.
// We use pgx's stdlib adapter so goose (which expects *sql.DB) works with our pgxpool setup.
func runMigrations(db *database.DB, log *zap.Logger) error {
	goose.SetLogger(goose.NopLogger())

	// pgx v5 stdlib adapter gives goose the *sql.DB it needs
	sqlDB, err := db.StdDB()
	if err != nil {
		return fmt.Errorf("migrate: obtain stdlib db: %w", err)
	}

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("migrate: set dialect: %w", err)
	}

	if err := goose.Up(sqlDB, "migrations"); err != nil {
		log.Warn("goose migration result", zap.Error(err))
	}
	log.Info("migrations applied")
	return nil
}

// registerCorePlugins bootstraps all built-in plugins.
func registerCorePlugins(reg *plugins.Registry, log *zap.Logger) {
	corePlugins := []plugins.ActivityPlugin{
		&activity.QuizPlugin{},
		&activity.AssignmentPlugin{},
		&activity.CodingLabPlugin{},
	}
	for _, p := range corePlugins {
		if err := reg.RegisterActivity(p); err != nil {
			log.Error("failed to register plugin", zap.String("name", p.Meta().Name), zap.Error(err))
		} else {
			log.Info("plugin registered", zap.String("name", p.Meta().Name), zap.String("type", string(p.Meta().Type)))
		}
	}
}

// ── Auth adapters ─────────────────────────────────────────────────────────────
// These bridge the user domain types to the auth package interfaces,
// keeping auth free of user domain imports.

// userLoaderAdapter makes user.Repository satisfy auth.UserLoader.
type userLoaderAdapter struct{ repo user.Repository }

func (a *userLoaderAdapter) GetByEmail(ctx context.Context, email string) (*auth.UserRecord, error) {
	u, err := a.repo.GetByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	return &auth.UserRecord{
		ID: u.ID, Email: u.Email, Username: u.Username, FullName: u.FullName,
		Password: u.Password, Role: string(u.Role), IsActive: u.IsActive,
	}, nil
}

func (a *userLoaderAdapter) GetByID(ctx context.Context, id uuid.UUID) (*auth.UserRecord, error) {
	u, err := a.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &auth.UserRecord{
		ID: u.ID, Email: u.Email, Username: u.Username, FullName: u.FullName,
		Password: u.Password, Role: string(u.Role), IsActive: u.IsActive,
	}, nil
}

func (a *userLoaderAdapter) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	return a.repo.UpdateLastLogin(ctx, id)
}

// userRegistrarAdapter makes user.Service satisfy auth.UserRegistrar.
type userRegistrarAdapter struct{ svc user.Service }

func (a *userRegistrarAdapter) Register(ctx context.Context, input auth.RegisterInput) (*auth.UserRecord, error) {
	u, err := a.svc.Create(ctx, user.CreateUserInput{
		Email:    input.Email,
		Username: input.Username,
		FullName: input.FullName,
		Password: input.Password,
		Role:     user.RoleStudent,
	})
	if err != nil {
		if err == user.ErrDuplicateEmail {
			return nil, auth.ErrRegDuplicateEmail
		}
		if err == user.ErrDuplicateUsername {
			return nil, auth.ErrRegDuplicateUsername
		}
		return nil, err
	}
	return &auth.UserRecord{
		ID: u.ID, Email: u.Email, Username: u.Username, FullName: u.FullName,
		Role: string(u.Role), IsActive: u.IsActive,
	}, nil
}

// timeGreeting returns a contextual greeting based on hour of day.
func timeGreeting() string {
	h := time.Now().Hour()
	switch {
	case h < 12:
		return "morning"
	case h < 17:
		return "afternoon"
	default:
		return "evening"
	}
}
