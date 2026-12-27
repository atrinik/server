// Package app composes service lifecycle without owning domain implementations.
package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/saving"
)

// Stage names a shutdown phase in its required order.
type Stage string

const (
	StageAdmissionStop         Stage = "admission-stop"
	StageConnectionDrain       Stage = "connection-drain"
	StageSimulationQuiesce     Stage = "simulation-quiesce"
	StagePersistenceCheckpoint Stage = "persistence-checkpoint"
	StageTelemetryFlush        Stage = "telemetry-flush"
)

var shutdownOrder = [...]Stage{
	StageAdmissionStop,
	StageConnectionDrain,
	StageSimulationQuiesce,
	StagePersistenceCheckpoint,
	StageTelemetryFlush,
}

// Hook performs one idempotent lifecycle stage.
type Hook interface {
	Run(context.Context) error
}

// HookFunc adapts a function to Hook.
type HookFunc func(context.Context) error

// Run executes hook.
func (hook HookFunc) Run(ctx context.Context) error { return hook(ctx) }

// App is the single owner of application startup and ordered shutdown.
type App struct {
	configuration config.Config
	logger        *observability.Logger
	mu            sync.Mutex
	started       bool
	stopped       bool
	hooks         map[Stage][]Hook
	health        *observability.Health
	metrics       *observability.Registry
}

// New constructs an unstarted application.
func New(configuration config.Config, logger *observability.Logger) *App {
	return &App{
		configuration: configuration,
		logger:        logger,
		hooks:         make(map[Stage][]Hook),
		health:        &observability.Health{},
		metrics:       observability.DefaultRegistry(),
	}
}

// Metrics is where services record what they do.
func (application *App) Metrics() *observability.Registry { return application.metrics }

// Register adds an ordered shutdown hook before startup.
func (application *App) Register(stage Stage, hook Hook) error {
	application.mu.Lock()
	defer application.mu.Unlock()
	if application.started || hook == nil {
		return errors.New("shutdown hooks must be non-nil and registered before startup")
	}
	if !validStage(stage) {
		return errors.New("unknown shutdown stage")
	}
	application.hooks[stage] = append(application.hooks[stage], hook)
	return nil
}

// Start validates configuration and transitions the application once.
func (application *App) Start(ctx context.Context) error {
	application.mu.Lock()
	defer application.mu.Unlock()
	if err := application.configuration.Validate(); err != nil {
		return err
	}
	if application.started {
		return errors.New("application already started")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	application.started = true
	application.health.SetReady(false, "the server is starting")
	application.logger.Event(ctx, slog.LevelInfo, "lifecycle", "server.start", "application lifecycle started")
	return nil
}

// SetReady says that players can connect, and what they can do.
func (application *App) SetReady(what string) { application.health.SetReady(true, what) }

// Ticked records one tick of the game and how long its parts took.
func (application *App) Ticked(ticked game.Ticked) {
	application.health.Tick(time.Now())
	for part, took := range map[string]time.Duration{"weather": ticked.Weather, "walking": ticked.Walking, "fights": ticked.Fights, "creatures": ticked.Creatures, "items": ticked.Items,
		"paths": ticked.Paths, "telling": ticked.Telling, "saving": ticked.Saving, "all": ticked.All()} {
		_ = application.metrics.Observe("atrinik_tick_seconds", took.Seconds(), map[string]string{"part": part})
	}
	for kind, count := range map[string]int{"calm": ticked.Awake - ticked.Hunting, "hunting": ticked.Hunting} {
		_ = application.metrics.SetGauge("atrinik_creatures_awake", uint64(count), map[string]string{"kind": kind})
	}
	_ = application.metrics.SetGauge("atrinik_dropped_items", uint64(ticked.Dropped), nil)
	if ticked.Early > 0 {
		_ = application.metrics.AddCounter("atrinik_limits_reached_total", uint64(ticked.Early), map[string]string{"limit": "dropped-items"})
	}
	for name, count := range map[string]int{"atrinik_path_searches_total": ticked.Searches, "atrinik_path_places_total": ticked.Places,
		"atrinik_path_searches_waited_total": ticked.Waited} {
		_ = application.metrics.AddCounter(name, uint64(count), nil)
	}
}

// Fought records a fight that a player has won or lost, by the level of who has
// died.
func (application *App) Fought(level int64, isWon bool) {
	result, levels := "lost", "from-50"
	if isWon {
		result = "won"
	}
	for _, band := range [...]struct {
		below int64
		name  string
	}{{5, "from-1"}, {10, "from-5"}, {20, "from-10"}, {50, "from-20"}} {
		if level < band.below {
			levels = band.name
			break
		}
	}
	_ = application.metrics.AddCounter("atrinik_fights_total", 1, map[string]string{"result": result, "levels": levels})
}

// Dyed records items that were dyed or washed.
func (application *App) Dyed(isWashed bool, count int64) {
	what := "dyed"
	if isWashed {
		what = "washed"
	}
	_ = application.metrics.AddCounter("atrinik_dyeing_total", uint64(count), map[string]string{"what": what})
}

// Changed records a look that was changed.
func (application *App) Changed() {
	_ = application.metrics.AddCounter("atrinik_looks_total", 1, map[string]string{"what": "changed"})
}

// Unknown records items that a character has and the world does not know.
func (application *App) Unknown(count int) {
	_ = application.metrics.AddCounter("atrinik_unknown_items_total", uint64(count), nil)
	application.logger.Event(context.Background(), slog.LevelWarn, "content", "items.unknown",
		"a character has items that this world does not know; they are kept, but cannot be used")
}

// Saved records one try to save characters.
func (application *App) Saved(report saving.Report) {
	result := "committed"
	if report.Err != nil {
		result = "rolled-back"
	} else {
		_ = application.metrics.AddCounter("atrinik_saved_characters_total", uint64(report.Characters), nil)
	}
	_ = application.metrics.AddCounter("atrinik_saves_total", 1, map[string]string{"result": result})
	_ = application.metrics.Observe("atrinik_operation_seconds", report.Took.Seconds(), map[string]string{"operation": "save"})
}

// Saving records that saving has stopped working, or works again.
func (application *App) Saving(works bool) {
	application.health.SetSaving(works, "what players do cannot be saved")
	if works {
		application.logger.Event(context.Background(), slog.LevelInfo, "storage", "save.works", "what players do is saved again")
		return
	}
	application.logger.Event(context.Background(), slog.LevelError, "storage", "save.failed",
		"what players do cannot be saved; the disk may be full; the server keeps trying, and must not be stopped before that works")
}

// Shutdown runs all registered hooks in fixed stage order and joins failures.
func (application *App) Shutdown(ctx context.Context) error {
	application.mu.Lock()
	if !application.started || application.stopped {
		application.mu.Unlock()
		return errors.New("application is not running")
	}
	application.stopped = true
	application.health.SetReady(false, "the server is stopping")
	hooks := make(map[Stage][]Hook, len(application.hooks))
	for stage, registered := range application.hooks {
		hooks[stage] = append([]Hook(nil), registered...)
	}
	application.mu.Unlock()

	var failures []error
	for _, stage := range shutdownOrder {
		for _, hook := range hooks[stage] {
			if err := runHook(ctx, hook); err != nil {
				failures = append(failures, err)
			}
		}
		application.logger.Event(ctx, slog.LevelInfo, "lifecycle", "server.shutdown.stage", "shutdown stage complete", observability.String("stage", string(stage)))
	}
	return errors.Join(failures...)
}

func runHook(ctx context.Context, hook Hook) (failure error) {
	defer func() {
		if recover() != nil {
			failure = errors.New("shutdown hook panicked")
		}
	}()
	return hook.Run(ctx)
}

// DiagnosticSnapshot is a bounded immutable response for a local console or sidecar.
type DiagnosticSnapshot struct {
	Health  observability.HealthSnapshot `json:"health"`
	Metrics string                       `json:"openmetrics"`
}

// Diagnostics authorizes with the configured token and copies current health and metrics.
func (application *App) Diagnostics(token string, now time.Time) (DiagnosticSnapshot, error) {
	configured := application.configuration.AdminToken
	if configured == "" || len(token) > 4_096 {
		return DiagnosticSnapshot{}, errors.New("diagnostics are disabled or authorization failed")
	}
	configuredDigest := sha256.Sum256([]byte(configured))
	candidateDigest := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(candidateDigest[:], configuredDigest[:]) != 1 {
		return DiagnosticSnapshot{}, errors.New("diagnostics are disabled or authorization failed")
	}
	metrics, err := application.metrics.OpenMetrics(256 * 1024)
	if err != nil {
		return DiagnosticSnapshot{}, err
	}
	return DiagnosticSnapshot{
		Health:  application.health.Snapshot(now, 5*time.Second),
		Metrics: string(metrics),
	}, nil
}

func validStage(candidate Stage) bool {
	for _, stage := range shutdownOrder {
		if candidate == stage {
			return true
		}
	}
	return false
}
