// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package factory

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/pprof"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bborbe/errors"
	libhttp "github.com/bborbe/http"
	liblog "github.com/bborbe/log"
	librun "github.com/bborbe/run"
	libtime "github.com/bborbe/time"
	"github.com/golang/glog"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/bborbe/claude-code-router/pkg"
	"github.com/bborbe/claude-code-router/pkg/codex"
	"github.com/bborbe/claude-code-router/pkg/handler"
	"github.com/bborbe/claude-code-router/pkg/reloader"
)

// RouterOptionFunc configures CreateRouterFromConfig beyond the parsed Config.
// Options are test seams (e.g. an isolated Prometheus registry) that do
// not belong on the YAML-deserialized Config struct.
type RouterOptionFunc func(*routerOptions)

type routerOptions struct {
	metricsRegisterer prometheus.Registerer
	currentDateTime   libtime.CurrentDateTimeGetter
	waiterDuration    libtime.WaiterDuration
	frontendFS        fs.FS
	slotRegistry      *handler.SlotRegistry
	coldGateRegistry  *handler.ColdGateRegistry
}

// WithFrontendFS overrides the embedded frontend build the root page
// handler serves. Defaults to nil, which answers 503 "frontend not built";
// main passes the fs.Sub tree of the embedded frontend/dist, tests pass a
// fstest.MapFS fixture.
func WithFrontendFS(dist fs.FS) RouterOptionFunc {
	return func(o *routerOptions) {
		o.frontendFS = dist
	}
}

// WithMetricsRegisterer overrides the Prometheus registerer used for
// ccrouter_* metrics. Defaults to prometheus.DefaultRegisterer. Tests pass
// an isolated registry to avoid racing on the process-global default.
func WithMetricsRegisterer(reg prometheus.Registerer) RouterOptionFunc {
	return func(o *routerOptions) {
		o.metricsRegisterer = reg
	}
}

// WithCurrentDateTime overrides the clock used for time-window
// eligibility and the router's timestamps. Defaults to
// libtime.NewCurrentDateTime(). Tests pass a fixed clock
// (libtime.NewCurrentDateTime() + SetNow) for deterministic window
// checks (spec 014).
func WithCurrentDateTime(clock libtime.CurrentDateTimeGetter) RouterOptionFunc {
	return func(o *routerOptions) {
		o.currentDateTime = clock
	}
}

// WithWaiterDuration overrides the waiter that times every member and host
// limiter's queue wait (maxConcurrentWaitSeconds). Defaults to
// libtime.NewWaiterDuration(). Tests pass the counterfeiter WaiterDuration
// mock to decide exactly when a queued request times out instead of
// sleeping through a real timer.
func WithWaiterDuration(waiter libtime.WaiterDuration) RouterOptionFunc {
	return func(o *routerOptions) {
		o.waiterDuration = waiter
	}
}

// WithSlotRegistry sets the registry that owns the host and member in-flight
// counts. Passing the same registry to every CreateRouterFromConfig call is
// what keeps requests still running on an old handler tree counted after a
// SIGHUP reload. Defaults to a fresh registry, i.e. counts start at zero.
func WithSlotRegistry(registry *handler.SlotRegistry) RouterOptionFunc {
	return func(o *routerOptions) {
		o.slotRegistry = registry
	}
}

// WithColdGateRegistry sets the registry that owns the cold-start gates'
// admission state. Passing the same registry to every CreateRouterFromConfig
// call is what keeps an established session warm across a SIGHUP reload.
// Defaults to a fresh registry, i.e. every session starts cold.
func WithColdGateRegistry(registry *handler.ColdGateRegistry) RouterOptionFunc {
	return func(o *routerOptions) {
		o.coldGateRegistry = registry
	}
}

// CreateServer loads the config at configPath, wires the model router
// + per-provider proxies, and returns a run.Func that starts the HTTP
// listener with graceful shutdown on ctx cancel.
func CreateServer(ctx context.Context, listen, configPath string) (librun.Func, error) {
	return CreateServerWithFrontend(ctx, listen, configPath, nil)
}

// CreateServerWithFrontend is CreateServer with the embedded frontend build
// the root page handler serves. main passes the fs.Sub tree of
// frontendDist; the option is carried into every SIGHUP rebuild so the
// reloaded handler tree serves the same page. A nil dist answers 503 on /
// and leaves /api/slots unaffected.
func CreateServerWithFrontend(
	ctx context.Context,
	listen, configPath string,
	dist fs.FS,
) (librun.Func, error) {
	if os.Getenv("ROUTER_AUTH_KEY") != "" {
		return nil, errors.New(
			ctx,
			"ROUTER_AUTH_KEY is no longer supported: remove it from the environment and configure allowedApiKeys in the config instead",
		)
	}
	cfg, err := pkg.Load(ctx, configPath)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "load config")
	}
	// One registry of each kind for the life of the process: every reloaded
	// handler tree admits against the state of the trees before it.
	slots := WithSlotRegistry(handler.NewSlotRegistry())
	coldGates := WithColdGateRegistry(handler.NewColdGateRegistry())
	router, err := CreateRouterFromConfig(ctx, cfg, WithFrontendFS(dist), slots, coldGates)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "build router")
	}
	reloader := reloader.NewReloader(
		configPath,
		router,
		func(ctx context.Context, cfg *pkg.Config) (http.Handler, error) {
			// On SIGHUP reload, CreateRouterFromConfig re-runs metrics.Register. At
			// startup (the direct call above) collectors registered on DefaultRegisterer;
			// a second Register on the same registerer returns AlreadyRegisteredError,
			// which master made fatal. Re-registering on a per-reload registry avoids
			// the duplicate error, and /metrics is wired to the active handler's own
			// registerer (buildMux → promhttp.HandlerFor), so the reloaded handler's
			// fresh counters are scraped immediately — no restart, no stale ccrouter_*
			// series. The per-reload registry is seeded with the standard Go + process
			// collectors (NewReloadRegistry) so go_gc_* / process_* series stay
			// exposed across reloads.
			return CreateRouterFromConfig(
				ctx,
				cfg,
				WithMetricsRegisterer(NewReloadRegistry()),
				WithFrontendFS(dist),
				slots,
				coldGates,
			)
		},
	)
	reloader.SeedConfig(cfg)
	go reloader.RunSighupLoop(ctx)
	return libhttp.NewServer(listen, reloader, streamingServerTimeouts), nil
}

// NewReloadRegistry returns the Prometheus registry a reloaded handler tree
// registers its ccrouter_* collectors on. A bare prometheus.NewRegistry() is
// empty; seeding it with the standard Go + process collectors (the set
// DefaultRegisterer carries at startup) keeps go_gc_* / process_* series
// exposed on /metrics across reloads. /metrics serves the active handler's
// own registerer (buildMux → promhttp.HandlerFor), so the reloaded counters
// are scraped immediately after the handler swap.
func NewReloadRegistry() *prometheus.Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return reg
}

// traceDir returns the fixed trace directory path.
// Expand ~ via os.UserHomeDir to handle the tilde in ~/.claude-code-router/trace/.
func traceDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		// Fallback: trace writes go to /tmp instead of ~. Warn so the
		// operator knows where files actually landed (their
		// `rm ~/.claude-code-router/trace/*.json` cleanup would miss them).
		fallback := filepath.Join(os.TempDir(), ".claude-code-router", "trace")
		glog.Warningf("home dir lookup failed, trace files will land in %s: %v", fallback, err)
		return fallback
	}
	return filepath.Join(home, ".claude-code-router", "trace")
}

// streamingServerTimeouts raises libhttp.NewServer's default 30s
// ReadTimeout + 30s WriteTimeout to values that fit LLM-proxy streaming
// while still bounding stuck connections — full chain:
//
//	claude → router (POST body)  — ReadTimeout 5min  (large /compact context, localhost transfer in <5s normally)
//	router → api → router        — transport ResponseHeaderTimeout 5min (TTFB)
//	router → claude (SSE stream) — WriteTimeout 10min (worst observed body stream ~1min; 10min is generous 10x headroom)
//
// Defaults killed `/compact` two ways: ReadTimeout=30s cut off a large
// session-context upload mid-flight; WriteTimeout=30s killed any SSE
// response that streamed >30s (most /compact bodies). Setting these
// to 0 (unlimited) would risk a wedged Anthropic outage piling up
// goroutines forever as claude-code's SDK retries — so we cap at
// generous-but-finite values that surface real wedges as clean
// timeouts the operator can investigate.
//
// ReadHeaderTimeout (10s) and IdleTimeout (60s) stay at defaults —
// those cap pre-body header reads and idle-keepalive recycling, both
// of which are safe to bound at single-digit seconds even for streaming.
func streamingServerTimeouts(o *libhttp.ServerOptions) {
	o.ReadTimeout = 5 * time.Minute
	o.WriteTimeout = 10 * time.Minute
}

// providerKeys returns the provider names in YAML declaration order when the
// config was loaded from YAML (Config.ProviderOrder populated by
// UnmarshalYAML), else sorted for determinism (programmatically built configs
// and tests). The router's "first glob match wins" routing depends on this
// order when two providers share a model glob — the first-declared provider
// owns the keyless traffic, a later one is reached only by an allowedApiKeys
// pin (spec 010).
func providerKeys(ctx context.Context, cfg *pkg.Config) []string {
	if len(cfg.ProviderOrder) > 0 {
		return cfg.ProviderOrder
	}
	keys := make([]string, 0, len(cfg.Providers))
	for k := range cfg.Providers {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// defaultMaxConcurrentWaitSeconds is the queue timeout applied when a
// capped provider's maxConcurrentWaitSeconds is absent, 0, or negative
// (spec DB 5).
const defaultMaxConcurrentWaitSeconds = 30

// resolveMaxConcurrentWait turns a configured maxConcurrentWaitSeconds into
// the queue timeout, applying defaultMaxConcurrentWaitSeconds when it is
// absent, 0, or negative. Member limiters and host limiters share it so the
// two cannot resolve the same config value differently.
func resolveMaxConcurrentWait(waitSeconds int) time.Duration {
	if waitSeconds <= 0 {
		waitSeconds = defaultMaxConcurrentWaitSeconds
	}
	return time.Duration(waitSeconds) * time.Second
}

// defaultThrottleMaxDelaySeconds is the pacing-delay upper bound applied
// when an enabled provider's throttleMaxDelaySeconds is absent, 0, or
// negative (spec DB 4).
const defaultThrottleMaxDelaySeconds = 30

// coldGateHandler wraps a provider's upstream pool handler in the per-provider
// cold-start admission gate (spec 019), wired to the four additive collectors
// and to the spec-020 TTFT backpressure controller (when one is configured), so
// the gate admits against the controller's live effective budget. A provider
// with both cold knobs absent, 0, or negative gets the pool handler unchanged
// (its no-op path), so an unconfigured router is byte-for-byte unchanged. The
// max-wait argument is 0 so the handler's own default is the single source of
// truth (a factory copy would silently shadow a later change), and a
// non-positive session window likewise resolves to the handler's 600-second
// default. now is the router's injected clock. registry holds the gate's
// admission state across reloads. A nil backpressure makes this
// identical to the pre-spec-020 gate.
func coldGateHandler(
	next http.Handler,
	name string,
	prov pkg.Provider,
	backpressure *handler.TTFTBackpressure,
	now func() libtime.DateTime,
	metrics *handler.Metrics,
	registry *handler.ColdGateRegistry,
) http.Handler {
	return handler.NewColdStartGateWithRegistry(
		next,
		name,
		prov.ColdPrefillBudgetTokens,
		backpressure,
		time.Duration(prov.ColdSessionWindowSeconds)*time.Second,
		prov.NewSessionRatePerMinute,
		0,
		now,
		handler.ColdGateMetrics{
			Delayed: metrics.ColdAdmissionDelayedTotal,
			Refused: metrics.ColdAdmissionRefusedTotal,
			TTFT:    metrics.ColdTTFTSeconds,
		},
		registry,
	)
}

// newRouterOptions returns the production defaults with opts applied.
func newRouterOptions(ctx context.Context, opts []RouterOptionFunc) (*routerOptions, error) {
	o := &routerOptions{
		metricsRegisterer: prometheus.DefaultRegisterer,
		currentDateTime:   libtime.NewCurrentDateTime(),
		waiterDuration:    libtime.NewWaiterDuration(),
		slotRegistry:      handler.NewSlotRegistry(),
		coldGateRegistry:  handler.NewColdGateRegistry(),
	}
	for _, opt := range opts {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		opt(o)
	}
	return o, nil
}

// CreateRouterFromConfig builds the HTTP handler tree from a parsed
// config: per-provider upstream pools (each member its own reverse proxy,
// token-swap transport, and concurrency limiter), a model-name dispatcher
// on /v1/, and the canonical admin endpoints (/healthz, /readiness,
// /metrics, /setloglevel/, /gc). The model router emits its own structured
// one-line log per request at V(1)
// (`[req] METHOD path model=... provider=... status=... latency=...`),
// so no outer logging wrapper is needed — admin endpoints stay quiet.
//
//nolint:funlen,gocognit // per-provider/per-upstream wiring with per-loop ctx cancellation checks
func CreateRouterFromConfig(
	ctx context.Context,
	cfg *pkg.Config,
	opts ...RouterOptionFunc,
) (http.Handler, error) {
	o, err := newRouterOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	providerHandlers := make(map[string]http.Handler, len(cfg.Providers))
	// Per-provider concurrency state consumed by the model-pool closures
	// (spec 013): upFree records each upstream's live free-slot predicate and
	// upInFlight each upstream's live in-flight counter (both nil for uncapped
	// members), both keyed by provider name and indexed identically to the
	// provider's upstream list.
	upFree := make(map[string][]func() bool, len(cfg.Providers))
	upInFlight := make(map[string][]func() int, len(cfg.Providers))
	// upQueued is the queued counterpart of upInFlight: each provider's
	// per-member count of requests blocked waiting for a member slot, nil
	// for an uncapped member. The two feed the exported dispatched/queued
	// gauge pair (registerProviderInFlight).
	upQueued := make(map[string][]func() int, len(cfg.Providers))
	// upLimits is each provider's concurrency limit in force, evaluated at
	// scrape time over its currently eligible members — the denominator the
	// exported ccrouter_provider_limit gauge pairs with dispatched/queued.
	upLimits := make(map[string]func() float64, len(cfg.Providers))
	// upTargets is each provider's per-member static description (label and
	// cap) for the live slot-load page's multi-target rows, indexed
	// identically to the provider's upstream list.
	upTargets := make(map[string][]handler.SlotTargetSpec, len(cfg.Providers))
	// One shared HostLimiter per distinct upstream host (spec 019), keyed
	// by pkg.UpstreamHostKey. Every member resolving to the same host —
	// across providers and across pool members — is wrapped by the same
	// instance, so they draw from one budget.
	hostLimiters := make(map[string]*handler.HostLimiter)
	// The caps this config puts in force, committed only once the tree is
	// complete, so a failed reload changes nothing for the running tree.
	slotPlan := o.slotRegistry.Plan()
	var routes []handler.ModelRoute

	// Metrics must exist before the per-provider loop so the throttle gate
	// can receive metrics.ThrottledTotal (spec 018). NewMetrics is
	// side-effect-free (builds collectors, pre-initializes aliases), so
	// building it earlier changes nothing for the Register call and the
	// model router, both of which keep referencing metrics below.
	metrics := handler.NewMetrics(cfg.Aliases, o.currentDateTime)
	// The live slot-load view reads the same per-provider closures the
	// exported dispatched/queued/limit gauges read, plus a rolling 5-minute
	// window fed from the router's own observation points. The provider maps
	// are populated in the loop below; the tracker reads them at snapshot
	// time, so constructing it here is safe.
	slotLoad := handler.NewSlotLoadTracker(
		o.currentDateTime,
		upInFlight,
		upQueued,
		upLimits,
		upTargets,
	)
	metrics.SetSlotLoad(slotLoad)
	// Queue waits are observed into both the Prometheus histogram and the
	// tracker through one observer, so the live p95 and the exported
	// ccrouter_queue_wait_seconds come from the same observations.
	queueWait := handler.NewQueueWaitObserver(metrics.QueueWaitSeconds, slotLoad)

	for _, name := range providerKeys(ctx, cfg) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		prov := cfg.Providers[name]
		// Pre-initialize this provider's rejection series before the router
		// serves: `reason` is a bounded enum, so an unfired reason would
		// otherwise have no series and `rate(...)` would return no data
		// rather than 0 (see Metrics.PreInitRejection).
		metrics.PreInitRejection(name)
		members, caps, inflights, queueds, err := buildUpstreamMembers(
			ctx,
			name,
			prov,
			cfg.DefaultToken,
			cfg.UpstreamHostLimits,
			o.currentDateTime,
			o.waiterDuration,
			queueWait,
			hostLimiters,
			slotPlan,
		)
		if err != nil {
			return nil, err
		}
		upFree[name] = memberFrees(members)
		upInFlight[name] = inflights
		upQueued[name] = queueds
		upLimits[name] = func() float64 { return handler.ProviderLimit(members, caps) }
		upTargets[name] = buildSlotTargets(prov.UpstreamList(), caps)
		// The TTFT backpressure controller is constructed alongside the
		// cold-start gate (spec 020) and adjusts that gate's effective
		// budget. It is nil — inert — unless both the cold budget and the
		// TTFT threshold are configured, so an unconfigured provider gets
		// the pre-spec-020 gate unchanged.
		backpressure := handler.NewTTFTBackpressure(
			name,
			prov.ColdPrefillBudgetTokens,
			prov.TtftBackpressureThresholdSeconds,
			o.currentDateTime.Now,
			metrics.ColdPrefillBudgetTokens,
		)
		providerHandler := newProviderPoolHandler(ctx, members, prov)
		// The cold-start admission gate wraps the provider's pool handler
		// (spec 019), wired to the backpressure controller (spec 020), and
		// sits INSIDE the throttle gate and the breaker — the innermost gate
		// before the pool.
		providerHandler = coldGateHandler(
			providerHandler,
			name,
			prov,
			backpressure,
			o.currentDateTime.Now,
			metrics,
			o.coldGateRegistry,
		)
		// The adaptive 429 delay gate wraps the cold gate (spec 018): an
		// enabled provider (Throttle429Threshold > 0) paces requests
		// destined for this pool while it is under sustained 429 pressure;
		// a disabled provider returns the inner handler unchanged. The value
		// stored in providerHandlers[name] is the wrapped handler, so both
		// glob-routed and default-provider traffic pass through the gate. A
		// negative or absent ThrottleMaxDelaySeconds resolves to the 30s
		// default.
		maxDelaySeconds := prov.ThrottleMaxDelaySeconds
		if maxDelaySeconds <= 0 {
			maxDelaySeconds = defaultThrottleMaxDelaySeconds
		}
		providerHandler = handler.NewThrottleGate(
			providerHandler,
			name,
			prov.Throttle429Threshold,
			time.Duration(maxDelaySeconds)*time.Second,
			o.currentDateTime.Now,
			metrics.ThrottledTotal,
		)
		// The circuit breaker wraps everything, OUTERMOST (spec 020), so an
		// open breaker short-circuits the whole provider — the throttle gate
		// and the cold gate are never reached while it is open. A provider
		// with no BreakerFailureThreshold gets the inner handler unchanged.
		providerHandler = handler.NewCircuitBreaker(
			providerHandler,
			name,
			prov.BreakerFailureThreshold,
			o.currentDateTime.Now,
			metrics.BreakerStateTransitionsTotal,
		)
		providerHandlers[name] = providerHandler
		for _, pattern := range prov.Models {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			routes = append(routes, handler.ModelRoute{
				Pattern:               pattern,
				ProviderName:          name,
				Handler:               providerHandler,
				RequiresLeadingSystem: prov.RequiresLeadingSystem,
				AllowedApiKeys:        prov.AllowedApiKeys,
			})
		}
	}

	defaultHandler, ok := providerHandlers[cfg.Router.DefaultProvider]
	if !ok {
		// Defensive: Config.Validate already caught this, but keep the
		// safety net so future callers of CreateRouterFromConfig can't
		// bypass it.
		return nil, errors.New(
			ctx,
			fmt.Sprintf("default_provider %q not in providers", cfg.Router.DefaultProvider),
		)
	}

	// Build the model-pool table (spec 013): each config member becomes a
	// runtime member carrying the provider's handler plus live load and
	// saturation closures. InFlight is the provider's total in-flight (sum
	// over its upstream counters, nil entries as 0) — the load the pool's
	// least-loaded and overflow selection reads. Saturated is the provider
	// being at capacity: every capped upstream is at its cap, and a single
	// uncapped upstream makes it never saturated. Config.Validate
	// guarantees the provider exists; the lookup failure is a defensive
	// safety net for direct CreateRouterFromConfig callers that bypass
	// Load.
	modelPools, err := buildModelPools(ctx, cfg.ModelPools, providerHandlers, upFree, upInFlight)
	if err != nil {
		return nil, err
	}

	if err := metrics.Register(o.metricsRegisterer); err != nil {
		return nil, errors.Wrapf(ctx, err, "register metrics")
	}
	if err := registerUpstreamInFlight(ctx, o.metricsRegisterer, hostLimiters); err != nil {
		return nil, err
	}
	if err := registerProviderInFlight(ctx, o.metricsRegisterer, upInFlight, upQueued, upLimits); err != nil {
		return nil, err
	}
	providerAliases := make(map[string]handler.ProviderAliasConfig, len(cfg.Providers))
	for name, prov := range cfg.Providers {
		providerAliases[name] = handler.ProviderAliasConfig{
			Aliases:             prov.Aliases,
			IgnoreGlobalAliases: prov.IgnoreGlobalAliases,
		}
	}
	modelRouter := handler.NewModelRouterWithProviderAliases(
		routes,
		cfg.Router.DefaultProvider,
		defaultHandler,
		cfg.Aliases,
		modelPools,
		providerAliases,
		liblog.DefaultSamplerFactory.Sampler(),
		metrics,
		o.currentDateTime,
	)

	// The inbound key set is the single auth registry resolved from the
	// config: the top-level allowedApiKeys when non-empty, else the union of
	// every provider's allowedApiKeys. The auth middleware (empty set ⇒ no-op)
	// and the model router (key routing, prompt 3) both consume this set.
	authKeys := cfg.AllowedApiKeySet()
	// /metrics serves the registerer this handler tree registered its
	// ccrouter_* collectors on (DefaultRegisterer at startup, the fresh
	// per-reload registry after a SIGHUP) so the scraped series always match
	// the active handler. Every supported registerer is a *prometheus.Registry,
	// which is also a prometheus.Gatherer; the fallback chain keeps /metrics
	// on the default registry (then an empty one) for exotic test seams.
	gatherer, ok := o.metricsRegisterer.(prometheus.Gatherer)
	if !ok {
		gatherer, ok = prometheus.DefaultRegisterer.(prometheus.Gatherer)
		if !ok {
			gatherer = prometheus.NewRegistry()
		}
	}
	mux := buildMux(modelRouter, gatherer, cfg.Trace, authKeys, slotLoad, o.frontendFS)
	slotPlan.Commit()
	o.coldGateRegistry.PublishTo(metrics.ColdTokensInFlight)
	return mux, nil
}

// newProviderPoolHandler builds a provider's upstream-pool handler with the
// provider-level stickySessions option: stickySessions: false disables
// session pinning for the pool. Upstream 429 failover applies to every
// multi-member pool regardless of this setting.
func newProviderPoolHandler(
	ctx context.Context,
	members []handler.UpstreamMember,
	prov pkg.Provider,
) http.Handler {
	return handler.NewUpstreamPoolHandlerWithOptions(
		ctx,
		members,
		liblog.DefaultSamplerFactory.Sampler(),
		!prov.StickySessionsEnabled(),
	)
}

// buildUpstreamMembers resolves one provider's upstreams into runtime pool
// members plus the parallel cap, in-flight and queued slices the model pools
// read (spec 013): caps[i] is upstream i's MaxConcurrentRequests, inflights[i]
// its live in-flight counter and queueds[i] its count of requests blocked
// waiting for a slot (both nil for an uncapped member). Each member is
// wrapped by its own concurrency limiter and then, outermost, by the shared
// per-host limiter for its upstream host (spec 019) — a request takes its host
// slot before its member slot. hostLimiters is mutated in place: the first
// member resolving to a host creates that host's limiter, so every member
// across every provider resolving to the same host draws from one budget.
func buildUpstreamMembers(
	ctx context.Context,
	name string,
	prov pkg.Provider,
	defaultToken string,
	hostLimits map[string]pkg.HostLimit,
	now libtime.CurrentDateTimeGetter,
	waiter libtime.WaiterDuration,
	queueWait handler.QueueWaitObserver,
	hostLimiters map[string]*handler.HostLimiter,
	slotPlan *handler.SlotPlan,
) ([]handler.UpstreamMember, []int, []func() int, []func() int, error) {
	upstreams := prov.UpstreamList()
	codexTokens, err := createCodexTokenSource(ctx, name, prov)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	members := make([]handler.UpstreamMember, 0, len(upstreams))
	caps := make([]int, 0, len(upstreams))
	inflights := make([]func() int, 0, len(upstreams))
	queueds := make([]func() int, 0, len(upstreams))
	for i, up := range upstreams {
		select {
		case <-ctx.Done():
			return nil, nil, nil, nil, ctx.Err()
		default:
		}
		upstream, err := url.Parse(up.Upstream)
		if err != nil {
			return nil, nil, nil, nil, errors.Wrapf(
				ctx,
				err,
				"provider %q: parse upstream %q",
				name,
				up.Upstream,
			)
		}
		token := memberToken(up, defaultToken, codexTokens)
		// Auth-swap OUTER, logging INNER: the V(3) [upstream.headers] line (inside
		// the logging roundtripper) must reflect the SWAPPED outbound
		// Authorization — the operator evidence of which effective token went out
		// (spec 015 AC 2, <redacted len=N> distinguishes the global key from an
		// override key). With logging outer the line would show the client's
		// pre-swap header instead. An empty token returns the logging transport
		// unchanged (passthrough), identical to today's no-op wiring.
		transport := buildMemberTransport(upstream, token, codexTokens)
		proxy := handler.NewAnthropicProxyHandler(upstream, transport)
		memberHandler := handler.NewSlotLimiter(
			proxy,
			name,
			slotPlan.Slot(
				memberSlotKey(name, i, up.Upstream, token),
				up.MaxConcurrentRequests,
			),
			resolveMaxConcurrentWait(up.MaxConcurrentWaitSeconds),
			waiter,
			now.Now,
			queueWait,
		)
		// Captured from the UNWRAPPED member limiter, before the host cap is
		// wrapped outside it (spec 019): least-loaded selection, spillover
		// selection and the exported dispatched/queued gauges read the
		// MEMBER's occupancy, not the host's, so a request waiting for a host
		// slot is attributed to no provider.
		inFlight, queued, free := memberCounters(memberHandler, up.MaxConcurrentRequests)
		// Host cap OUTSIDE the per-member limiter (spec 019): a request takes
		// its host slot first, then its member slot.
		memberHandler = hostLimiterFor(
			hostLimiters,
			hostLimits,
			pkg.UpstreamHostKey(upstream),
			waiter,
			slotPlan,
		).Wrap(memberHandler, name, queueWait)
		caps = append(caps, up.MaxConcurrentRequests)
		inflights = append(inflights, inFlight)
		queueds = append(queueds, queued)
		members = append(members, handler.UpstreamMember{
			Upstream: up.Upstream,
			Handler:  memberHandler,
			Weight:   up.Weight,
			InFlight: inFlight,
			Cap:      up.MaxConcurrentRequests,
			Free:     free,
			Window:   up.Window,
			Days:     up.Days,
			Now:      now.Now,
		})
	}
	return members, caps, inflights, queueds, nil
}

// memberToken returns a member's effective outbound token (spec 015): the
// member's own token wins (for legacy single-upstream configs
// normalizeUpstreams/UpstreamList already copied the provider-level token
// onto this member), else the top-level default_token, else empty — an empty
// effective token keeps the auth-swap no-op contract (client Authorization
// passes through). A codex member always gets the empty token: it
// authenticates by its OAuth file and never sends this one.
func memberToken(up pkg.Upstream, defaultToken string, codexTokens codex.TokenSource) string {
	if codexTokens != nil {
		return ""
	}
	if up.Token != "" {
		return up.Token
	}
	return defaultToken
}

// memberSlotKey names the in-flight count a pool member shares. Members of
// one provider with the same upstream and token share one count, because the
// upstream enforces its limit per key owner no matter which member (e.g. the
// day or the night one) sent the request. A member without a token passes the
// client's own credential through, so it keeps a count of its own, found
// again after a reload by its position. The token enters the key only as a
// digest, so the key can never leak it.
func memberSlotKey(provider string, index int, upstream, token string) string {
	owner := fmt.Sprintf("index:%d", index)
	if token != "" {
		owner = fmt.Sprintf("token:%x", sha256.Sum256([]byte(token)))
	}
	return strings.Join([]string{"member", provider, upstream, owner}, "\x00")
}

// buildSlotTargets returns the live page's static per-member descriptions
// (eligibility label and cap) for one provider, indexed identically to its
// upstream list. The label is derived from the member's window/days only —
// never its URL or token — so duplicate upstream URLs across members stay
// distinguished by index and label.
func buildSlotTargets(upstreams []pkg.Upstream, caps []int) []handler.SlotTargetSpec {
	targets := make([]handler.SlotTargetSpec, len(upstreams))
	for i := range upstreams {
		targets[i].Label = upstreams[i].EligibilityLabel()
		if i < len(caps) {
			targets[i].Cap = caps[i]
		}
	}
	return targets
}

// buildMemberTransport returns one upstream member's outbound transport:
// the logging roundtripper wrapped by the auth swap, or — for a codex
// provider — by the Codex transport, which owns auth (OAuth bearer +
// account headers) and the Anthropic<->Responses translation itself, so no
// auth-swap wrapper and no provider token apply.
func buildMemberTransport(
	upstream *url.URL,
	token string,
	codexTokens codex.TokenSource,
) http.RoundTripper {
	logging := handler.NewLoggingRoundTripper(
		handler.DefaultProxyTransport(),
		liblog.SamplerList{
			liblog.NewSampleTime(time.Second),
			liblog.NewSamplerGlogLevel(5),
		},
		libtime.NewCurrentDateTime(),
	)
	if codexTokens != nil {
		return codex.NewTransport(logging, upstream, codexTokens)
	}
	return handler.NewAuthSwapTransport(logging, token)
}

// createCodexTokenSource returns the shared Codex credential source for a
// `type: codex` provider, nil for every other provider. The source is
// process-wide per expanded credential path, so providers and SIGHUP
// reloads naming the same file serialize their refreshes on one lock.
func createCodexTokenSource(
	ctx context.Context,
	name string,
	prov pkg.Provider,
) (codex.TokenSource, error) {
	if prov.Type != pkg.ProviderTypeCodex {
		return nil, nil
	}
	path, err := pkg.ExpandTilde(prov.CodexAuthFile)
	if err != nil {
		return nil, errors.Wrapf(ctx, err, "provider %q: expand codexAuthFile", name)
	}
	now := libtime.NewCurrentDateTime()
	return codex.SharedFileTokenSource(
		path,
		codex.NewOAuthClient(&http.Client{Timeout: 30 * time.Second}, codex.TokenURL, now),
		now,
	), nil
}

// memberCounters returns a capped member's live in-flight count, queued
// count and free-slot predicate. All three are nil for an uncapped member:
// it is counted, because a later reload may cap it, but every reader treats
// a missing counter as 0 and a missing predicate as free. They are read from
// the handler as passed in — the caller captures them BEFORE wrapping the
// host limiter outside — so they report the member's own occupancy rather
// than the shared host's.
func memberCounters(
	memberHandler http.Handler,
	limit int,
) (inFlight func() int, queued func() int, free func() bool) {
	limiter, ok := memberHandler.(interface {
		InFlight() int
		Queued() int
		Available() bool
	})
	if !ok || limit <= 0 {
		return nil, nil, nil
	}
	return limiter.InFlight, limiter.Queued, limiter.Available
}

// registerUpstreamInFlight registers the ccrouter_upstream_inflight{host}
// collector (spec 019) on reg: one series per distinct upstream host this
// handler tree serves, read live from the shared host limiters. It is
// registered on the same registerer as the tree's other ccrouter_* series,
// so a SIGHUP reload (fresh registry) exposes the rebuilt tree's hosts.
// hostLimiters is complete and never mutated when this runs.
func registerUpstreamInFlight(
	ctx context.Context,
	reg prometheus.Registerer,
	hostLimiters map[string]*handler.HostLimiter,
) error {
	if err := reg.Register(handler.NewUpstreamInFlightCollector(hostLimiters)); err != nil {
		return errors.Wrapf(ctx, err, "register upstream inflight collector")
	}
	// ccrouter_upstream_limit{host}: each host's budget, the denominator for
	// the in-flight series above.
	if err := reg.Register(handler.NewUpstreamLimitCollector(hostLimiters)); err != nil {
		return errors.Wrapf(ctx, err, "register upstream limit collector")
	}
	return nil
}

// registerProviderInFlight registers the per-provider dispatched/queued
// gauge pair (ccrouter_provider_dispatched{provider} and
// ccrouter_provider_queued{provider}) on reg: one pair of series per
// provider this handler tree serves, read live from the provider's member
// concurrency limiters. dispatched and queued are the same
// provider-keyed, member-indexed slices the model pools read, so the
// exported pair always describes the limiters actually in the request
// path. Like registerUpstreamInFlight it is registered on the same
// registerer as the tree's other ccrouter_* series, so a SIGHUP reload
// (fresh registry) exposes the rebuilt tree's providers. It also registers
// ccrouter_provider_limit{provider} from limits, the per-provider limit in
// force, so load and limit are exported as one set. All maps are complete
// and never mutated when this runs.
func registerProviderInFlight(
	ctx context.Context,
	reg prometheus.Registerer,
	dispatched map[string][]func() int,
	queued map[string][]func() int,
	limits map[string]func() float64,
) error {
	if err := reg.Register(
		handler.NewProviderInFlightCollector(dispatched, queued),
	); err != nil {
		return errors.Wrapf(ctx, err, "register provider inflight collector")
	}
	if err := reg.Register(handler.NewProviderLimitCollector(limits)); err != nil {
		return errors.Wrapf(ctx, err, "register provider limit collector")
	}
	return nil
}

// hostLimiterFor returns the shared HostLimiter for hostKey, building it
// on first use from limits[hostKey] (absent key = unlimited). A host's
// maxConcurrentWaitSeconds <= 0 resolves to the 30s default
// (defaultMaxConcurrentWaitSeconds), and maxConcurrentRequests <= 0
// yields an unlimited limiter (spec 019 lenient validation).
func hostLimiterFor(
	hostLimiters map[string]*handler.HostLimiter,
	limits map[string]pkg.HostLimit,
	hostKey string,
	waiter libtime.WaiterDuration,
	slotPlan *handler.SlotPlan,
) *handler.HostLimiter {
	if limiter, ok := hostLimiters[hostKey]; ok {
		return limiter
	}
	limit := limits[hostKey]
	limiter := handler.NewSlotHostLimiter(
		slotPlan.Slot("host\x00"+hostKey, limit.MaxConcurrentRequests),
		resolveMaxConcurrentWait(limit.MaxConcurrentWaitSeconds),
		waiter,
	)
	hostLimiters[hostKey] = limiter
	return limiter
}

// buildModelPools builds the runtime model-pool table from config: for each
// pool name it resolves every member's provider handler (defensive —
// Config.Validate guarantees existence) and wires the InFlight/Saturated
// closures from the provider's per-upstream slots, so
// overflow and least-loaded selection read real production load. Extracted
// from CreateRouterFromConfig to keep that function's complexity under the
// maintidx gate.
func buildModelPools(
	ctx context.Context,
	cfgModelPools map[string][]pkg.ModelPoolMember,
	providerHandlers map[string]http.Handler,
	upFree map[string][]func() bool,
	upInFlight map[string][]func() int,
) (map[string]*handler.ModelPool, error) {
	modelPools := make(map[string]*handler.ModelPool, len(cfgModelPools))
	for name, cfgMembers := range cfgModelPools {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		members := make([]handler.ModelPoolMember, 0, len(cfgMembers))
		for _, m := range cfgMembers {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			default:
			}
			member, err := buildPoolMember(ctx, name, m, providerHandlers, upFree, upInFlight)
			if err != nil {
				return nil, err
			}
			members = append(members, member)
		}
		pool := handler.NewModelPool(ctx, members)
		if pool == nil {
			return nil, ctx.Err()
		}
		modelPools[name] = pool
	}
	return modelPools, nil
}

// buildPoolMember resolves one configured pool member to its runtime form:
// the provider's request handler plus the InFlight/Saturated closures that
// read the provider's per-upstream slots, so overflow
// and least-loaded selection see real production load. The provider lookup
// is defensive — Config.Validate guarantees it exists.
func buildPoolMember(
	ctx context.Context,
	poolName string,
	m pkg.ModelPoolMember,
	providerHandlers map[string]http.Handler,
	upFree map[string][]func() bool,
	upInFlight map[string][]func() int,
) (handler.ModelPoolMember, error) {
	providerHandler, ok := providerHandlers[m.Provider]
	if !ok {
		return handler.ModelPoolMember{}, errors.New(ctx, fmt.Sprintf(
			"model pool %q: provider %q has no handler",
			poolName, m.Provider,
		))
	}
	frees := upFree[m.Provider]
	inflights := upInFlight[m.Provider]
	return handler.ModelPoolMember{
		Provider: m.Provider,
		Model:    m.Model,
		Weight:   m.Weight,
		Overflow: m.Overflow,
		Handler:  providerHandler,
		InFlight: func() int {
			return sumInFlight(inflights)
		},
		Saturated: func() bool {
			return providerSaturated(frees)
		},
	}, nil
}

// sumInFlight totals a provider's per-upstream in-flight counters, treating
// nil (an uncapped upstream) as 0.
func sumInFlight(inflights []func() int) int {
	total := 0
	for _, fn := range inflights {
		if fn != nil {
			total += fn()
		}
	}
	return total
}

// memberFrees returns each member's free-slot predicate, indexed like
// members and nil for an uncapped one.
func memberFrees(members []handler.UpstreamMember) []func() bool {
	frees := make([]func() bool, len(members))
	for i := range members {
		frees[i] = members[i].Free
	}
	return frees
}

// providerSaturated reports whether a provider is at capacity: no capped
// upstream has a free slot, and a single uncapped upstream makes it never
// saturated. It asks for a free slot rather than comparing each member's own
// count with its cap, because members sharing a key also fill each other.
func providerSaturated(frees []func() bool) bool {
	if len(frees) == 0 {
		return false
	}
	for _, free := range frees {
		if free == nil || free() {
			return false
		}
	}
	return true
}

// registerPprof mounts the five standard net/http/pprof endpoints on mux,
// each behind NewAdminLoopbackGuard so only a loopback caller can profile the
// router. The guard wraps every endpoint individually — guarding only the
// index would leave /debug/pprof/cmdline, which publishes the process's argv,
// reachable from a remote caller. The router is a stdlib *http.ServeMux, so
// the handlers are registered directly rather than through a
// bborbe/http helper.
func registerPprof(mux *http.ServeMux) {
	guard := func(next http.Handler) http.Handler {
		return handler.NewAdminLoopbackGuard(next, handler.IsLoopbackRemoteAddr)
	}
	mux.Handle("/debug/pprof/", guard(http.HandlerFunc(pprof.Index)))
	mux.Handle("/debug/pprof/cmdline", guard(http.HandlerFunc(pprof.Cmdline)))
	mux.Handle("/debug/pprof/profile", guard(http.HandlerFunc(pprof.Profile)))
	mux.Handle("/debug/pprof/symbol", guard(http.HandlerFunc(pprof.Symbol)))
	mux.Handle("/debug/pprof/trace", guard(http.HandlerFunc(pprof.Trace)))
}

// buildMux wires the operator-local admin handlers and the model router
// into a ServeMux. Admin endpoints are: /healthz, /readiness, /metrics,
// /setloglevel/, /enabletrace, /disabletrace, /gc, the loopback-only
// /debug/pprof/ profiling endpoints, HEAD /{$}, GET /{$} (the slot-load
// dashboard), /assets/, /api/hello, and the catch-all 404 logger. The model
// router is wrapped, deepest first,
// in the session middleware (strips x-session-id outbound and carries it on
// the context for the upstream pool handler to pin on), then the auth
// middleware when allowedKeys is non-empty, then the trace middleware when
// trace is true — so the chain is trace → auth → session → modelRouter. Auth
// sits INSIDE trace so the trace middleware still observes x-api-key
// (redacted) and still captures requests auth rejects, while the header is
// gone before the request reaches the model router; session sits inside auth
// so x-session-id is read and stripped before dispatch and never reaches an
// upstream.
func buildMux(
	modelRouter http.Handler,
	metricsGatherer prometheus.Gatherer,
	trace bool,
	allowedKeys map[string]struct{},
	slotLoad *handler.SlotLoadTracker,
	frontendFS fs.FS,
) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/healthz", handler.NewHealthzHandler())
	mux.Handle("/readiness", libhttp.NewPrintHandler("OK"))
	// /metrics serves the active handler tree's own registerer
	// (DefaultRegisterer at startup, the fresh per-reload registry after a
	// SIGHUP) so the ccrouter_* application series always match the handler
	// that is serving requests. The startup default carries the go_* /
	// process_* series (useful for spotting GC pressure / memory growth on a
	// long-running router daemon); the per-reload registry is seeded with the
	// same set (NewReloadRegistry) so those series survive reloads too.
	mux.Handle("/metrics", promhttp.HandlerFor(metricsGatherer, promhttp.HandlerOpts{}))
	// The four state-changing admin routes are loopback-only: a non-loopback
	// caller gets HTTP 403 before any handler logic runs, so a remote attacker
	// can never toggle tracing, force GC, or change log levels even when they
	// are the only other caller. Read-only endpoints (/healthz, /readiness,
	// /metrics, HEAD /{$}) stay open to remote callers so health probes keep
	// working.
	mux.Handle(
		"/setloglevel/",
		handler.NewAdminLoopbackGuard(
			handler.NewSetLoglevelHandler(),
			handler.IsLoopbackRemoteAddr,
		),
	)
	mux.Handle(
		"/enabletrace",
		handler.NewAdminLoopbackGuard(
			handler.NewEnableTraceHandler(),
			handler.IsLoopbackRemoteAddr,
		),
	)
	mux.Handle(
		"/disabletrace",
		handler.NewAdminLoopbackGuard(
			handler.NewDisableTraceHandler(),
			handler.IsLoopbackRemoteAddr,
		),
	)
	mux.Handle(
		"/gc",
		handler.NewAdminLoopbackGuard(
			libhttp.NewGarbageCollectorHandler(),
			handler.IsLoopbackRemoteAddr,
		),
	)
	registerPprof(mux)
	v1Handler := http.Handler(handler.NewSessionMiddleware(modelRouter))
	v1Handler = handler.NewAuthMiddleware(v1Handler, allowedKeys)
	if trace {
		glog.V(2).Infof("trace enabled via config")
	}
	v1Handler = handler.NewTraceMiddleware(
		v1Handler,
		traceDir(),
		handler.DefaultTraceState(),
		trace,
	)
	mux.Handle("/v1/", v1Handler)
	// HEAD / -> 200: Claude Code probes the base URL for liveness before
	// dispatching its first /v1/messages on a fresh connection. Without
	// this the probe hits the catch-all and logs `[404] HEAD /` ahead of
	// every real request. The method-qualified pattern is more specific
	// than GET /{$} in the Go 1.22+ ServeMux for HEAD requests to the root,
	// so the probe answers 200 without reading the page.
	mux.Handle("HEAD /{$}", handler.NewRootLivenessHandler())
	// /api/hello -> 200: Claude Code HEAD-probes this path as a
	// connectivity check. Without this handler every probe (roughly one
	// per second per running session) hits the catch-all and logs
	// `[404] HEAD /api/hello`, burying the unknown-path signals the
	// logger exists to surface. Path-only pattern (any method) wins over
	// the "/" catch-all in the Go 1.22+ ServeMux.
	mux.Handle("/api/hello", handler.NewHelloHandler())
	// Live slot-load view: GET /api/slots is the in-process JSON snapshot,
	// GET / is the embedded React page polling it every 1.5 s. The page's
	// Vite build uses base "/", so its hashed assets are served under
	// /assets/ — the same subtree the page handler serves. GET /slots is
	// the page's old home; it redirects to /. All read-only, open like
	// /metrics.
	mux.Handle("GET /api/slots", handler.NewSlotLoadJSONHandler(slotLoad))
	slotLoadPage := handler.NewSlotLoadPageHandler(frontendFS)
	mux.Handle("GET /{$}", slotLoadPage)
	mux.Handle("GET /index.html", slotLoadPage)
	mux.Handle("GET /assets/", slotLoadPage)
	mux.Handle("GET /slots", http.RedirectHandler("/", http.StatusMovedPermanently))
	mux.Handle("GET /slots/{$}", http.RedirectHandler("/", http.StatusMovedPermanently))
	// Catch-all 404 logger — registered at "/" matches any path not
	// covered by a more specific pattern above. Logs at V(1) so unknown-
	// path probes (`/foo/bar`, typos like `/messages` without /v1) show
	// up alongside real traffic.
	mux.Handle("/", handler.NewNotFoundHandler())
	return mux
}
