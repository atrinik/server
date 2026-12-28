package observability

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	maxMetricSeries  = 512 // in a registry, whatever its labels allow
	maxLabelValues   = 64
	maxMetricBuckets = 32
	maxMetricHelp    = 160
	maxMetricUnit    = 32
)

var metricName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// MetricKind defines the allowed metric operations.
type MetricKind string

const (
	Counter   MetricKind = "counter"
	Gauge     MetricKind = "gauge"
	Histogram MetricKind = "histogram"
)

// Descriptor registers stable name, unit, labels, and histogram bounds.
type Descriptor struct {
	Name    string
	Help    string
	Unit    string
	Kind    MetricKind
	Labels  map[string][]string
	Buckets []float64
}

type series struct {
	value   uint64 // of counters and gauges, changed atomically
	buckets []uint64
	sum     float64
	count   uint64
}

// Registry stores bounded operational metrics. Gameplay never reads it.
type Registry struct {
	mu          sync.RWMutex
	descriptors map[string]Descriptor
	series      map[string]*series
}

// NewRegistry validates and registers a closed descriptor set.
func NewRegistry(descriptors []Descriptor) (*Registry, error) {
	registry := &Registry{descriptors: make(map[string]Descriptor, len(descriptors)), series: make(map[string]*series)}
	for _, descriptor := range descriptors {
		if len(descriptor.Name) > 120 || !metricName.MatchString(descriptor.Name) ||
			descriptor.Help == "" || len(descriptor.Help) > maxMetricHelp ||
			strings.ContainsAny(descriptor.Help, "\r\n\\") || descriptor.Unit == "" ||
			len(descriptor.Unit) > maxMetricUnit || !metricName.MatchString(descriptor.Unit) {
			return nil, errors.New("metric descriptor has invalid identity")
		}
		if _, duplicate := registry.descriptors[descriptor.Name]; duplicate {
			return nil, errors.New("duplicate metric descriptor")
		}
		if descriptor.Kind != Counter && descriptor.Kind != Gauge && descriptor.Kind != Histogram {
			return nil, errors.New("metric descriptor has invalid kind")
		}
		if descriptor.Kind != Histogram && len(descriptor.Buckets) != 0 {
			return nil, errors.New("only histograms may register buckets")
		}
		if len(descriptor.Labels) > 3 {
			return nil, errors.New("metric descriptor has too many labels")
		}
		labels := make(map[string][]string, len(descriptor.Labels))
		for name, values := range descriptor.Labels {
			if len(name) > maxFieldKey || !stableName.MatchString(name) || len(values) == 0 || len(values) > maxLabelValues {
				return nil, errors.New("metric label is unbounded")
			}
			for _, value := range values {
				if len(value) > maxFieldValue || !stableName.MatchString(value) {
					return nil, errors.New("metric label value is invalid")
				}
				if contains(labels[name], value) {
					return nil, errors.New("metric label value is duplicated")
				}
				labels[name] = append(labels[name], value)
			}
		}
		if len(descriptor.Buckets) > maxMetricBuckets {
			return nil, errors.New("histogram has too many buckets")
		}
		for index, bucket := range descriptor.Buckets {
			if math.IsNaN(bucket) || math.IsInf(bucket, 0) || bucket <= 0 || (index > 0 && bucket <= descriptor.Buckets[index-1]) {
				return nil, errors.New("histogram buckets must be finite, positive, and strictly increasing")
			}
		}
		descriptor.Labels = labels
		descriptor.Buckets = append([]float64(nil), descriptor.Buckets...)
		registry.descriptors[descriptor.Name] = descriptor
	}
	return registry, nil
}

// The kinds of messages of the browser play protocol, as labels. "unknown" is
// one that this server does not know.
var (
	SentKinds = []string{"unknown", "hello", "logged-in", "login-refused", "alive-check", "goodbye", "arrived", "pieces", "place", "sight", "positions",
		"characters", "refused", "leaving", "saving",
		"done", "inventory", "contents", "closed", "item-details", "reading",
		"own", "targeted", "fight", "died", "speech", "talk-ended", "line", "journal", "trade", "trade-ended", "dyed", "calendar", "weather", "lightning", "weather-called"}
	ReceivedKinds = []string{"unknown", "hello", "login", "resume", "token-received", "alive", "steps", "use-exit", "corrections",
		"register", "make-character", "name-character", "enter", "leave", "stay",
		"take", "take-all", "drop", "drop-money", "put", "wear", "take-off", "use-bag", "use-item", "examine", "open", "close",
		"target", "shoot", "cast", "set-quick-slot", "talk", "answer", "end-talk", "accept", "sell", "end-trade", "sit", "dye"}

	// CorrectionSizes are the distances in a report, from the smallest.
	CorrectionSizes = []string{"tiny", "small", "large", "huge"}
)

// defaultDescriptors are the complete M1 operational surface.
func defaultDescriptors() []Descriptor {
	return []Descriptor{
		{Name: "atrinik_connections_total", Help: "Accepted connections", Unit: "connections", Kind: Counter, Labels: map[string][]string{"result": {"accepted", "rejected"}}},
		{Name: "atrinik_connections_ended_total", Help: "Why accepted and refused connections ended", Unit: "connections", Kind: Counter, Labels: map[string][]string{"way": {"websocket", "webtransport"}, "reason": {"broken", "closed", "silence", "slow", "taken-over", "shutting-down", "server-full", "login-timeout", "bad-message", "feature-missing", "too-many-messages", "internal-error"}}},
		{Name: "atrinik_logins_total", Help: "Logins with a password, returns with a token and new accounts", Unit: "attempts", Kind: Counter, Labels: map[string][]string{"kind": {"password", "token", "register"}, "result": {"accepted", "denied", "over-limit", "error"}}},
		{Name: "atrinik_limits_reached_total", Help: "Limits that refused something", Unit: "refusals", Kind: Counter, Labels: map[string][]string{"limit": {"sockets", "connections", "connections-per-address", "waiting-per-address", "failed-logins-per-name", "failed-logins-per-address", "password-checks", "messages", "steps", "message-size", "bytes", "slow-browser", "piece-requests", "proxy-only", "page-downloads", "corrections", "character-names", "item-requests", "dropped-items"}}},
		{Name: "atrinik_packets_total", Help: "Validated protocol packets", Unit: "packets", Kind: Counter, Labels: map[string][]string{"direction": {"in", "out"}, "result": {"accepted", "rejected"}}},
		{Name: "atrinik_packet_bytes_total", Help: "Validated protocol packet bytes", Unit: "bytes", Kind: Counter, Labels: map[string][]string{"direction": {"in", "out"}}},
		{Name: "atrinik_messages_sent_total", Help: "Messages to browsers", Unit: "messages", Kind: Counter, Labels: map[string][]string{"kind": SentKinds}},
		{Name: "atrinik_message_bytes_sent_total", Help: "Bytes of messages to browsers", Unit: "bytes", Kind: Counter, Labels: map[string][]string{"kind": SentKinds}},
		{Name: "atrinik_messages_received_total", Help: "Messages from browsers that could be read", Unit: "messages", Kind: Counter, Labels: map[string][]string{"kind": ReceivedKinds}},
		{Name: "atrinik_message_bytes_received_total", Help: "Bytes of messages from browsers that could be read", Unit: "bytes", Kind: Counter, Labels: map[string][]string{"kind": ReceivedKinds}},
		{Name: "atrinik_positions_dropped_total", Help: "Positions that newer ones replaced before a slow connection took them", Unit: "positions", Kind: Counter},
		{Name: "atrinik_corrections_total", Help: "How often a player was not where the browser had foreseen, as browsers report it: tiny is less than 1/8 tile, small less than 1/2, large up to 2, huge more", Unit: "corrections", Kind: Counter, Labels: map[string][]string{"size": CorrectionSizes}},
		{Name: "atrinik_protocol_rejects_total", Help: "Protocol rejection categories", Unit: "packets", Kind: Counter, Labels: map[string][]string{"reason": {"malformed", "unsupported", "unauthorized", "over-limit"}}},
		{Name: "atrinik_pieces_listed_total", Help: "Pieces of the world that players were told of", Unit: "pieces", Kind: Counter},
		{Name: "atrinik_piece_requests_total", Help: "Requests for pieces of the world", Unit: "requests", Kind: Counter, Labels: map[string][]string{"result": {"accepted", "not-found", "over-limit", "rejected"}}},
		{Name: "atrinik_piece_bytes_total", Help: "Bytes of pieces that were sent", Unit: "bytes", Kind: Counter},
		{Name: "atrinik_position_datagrams_dropped_total", Help: "Messages with positions left out because the network took no more", Unit: "messages", Kind: Counter},
		{Name: "atrinik_queue_drops_total", Help: "Rejected bounded queue submissions", Unit: "commands", Kind: Counter, Labels: map[string][]string{"queue": {"simulation", "storage", "telemetry"}}},
		{Name: "atrinik_map_loads_total", Help: "Map load outcomes", Unit: "maps", Kind: Counter, Labels: map[string][]string{"result": {"accepted", "rejected"}}},
		{Name: "atrinik_saves_total", Help: "Persistence outcomes", Unit: "transactions", Kind: Counter, Labels: map[string][]string{"result": {"committed", "rolled-back"}}},
		{Name: "atrinik_saved_characters_total", Help: "Characters in the transactions that were committed", Unit: "characters", Kind: Counter},
		{Name: "atrinik_unsaved_seconds", Help: "Age of the oldest change to a character that is not saved", Unit: "seconds", Kind: Gauge},
		{Name: "atrinik_requests_refused_total", Help: "Requests at the list of characters and about items that were refused", Unit: "requests", Kind: Counter, Labels: map[string][]string{"reason": {"too-many-attempts", "cannot-save", "name-taken", "name-not-allowed", "name-missing", "too-many-characters", "stayed", "gone", "out-of-reach", "too-heavy", "too-many-items",
			"cannot-drop", "cannot-wear", "level-too-low", "cursed", "no-bag-slot", "not-for-group", "cannot-use", "locked", "trapped", "cannot-put", "not-possible", "not-yours", "no-target", "wrong-target", "nothing-to-shoot",
			"too-little-money", "missing-items", "sold-out", "price-changed", "not-taken", "already-known", "cannot-dye", "same-dye", "look-not-offered", "same-look", "not-pierced",
			"nothing-to-say", "not-understood", "interrupted", "too-little-mana", "no-ammunition", "too-wet", "weather-called", "no-weather-here", "other"}}},
		{Name: "atrinik_fights_total", Help: "Creatures that players have beaten, and characters of players that have died, by the level of who died", Unit: "fights", Kind: Counter,
			Labels: map[string][]string{"result": {"won", "lost"}, "levels": {"from-1", "from-5", "from-10", "from-20", "from-50"}}},
		{Name: "atrinik_dyeing_total", Help: "Items that players have dyed, one for each pot, and that were washed", Unit: "items", Kind: Counter, Labels: map[string][]string{"what": {"dyed", "washed"}}},
		{Name: "atrinik_looks_total", Help: "Characters that were made with choices for their look, and looks that were changed", Unit: "looks", Kind: Counter, Labels: map[string][]string{"what": {"chosen", "changed"}}},
		{Name: "atrinik_dropped_items", Help: "Stacks that players have dropped and that lie on the ground", Unit: "stacks", Kind: Gauge},
		{Name: "atrinik_unknown_items_total", Help: "Stacks of characters that came into the world whose items it does not know. They are kept", Unit: "stacks", Kind: Counter},
		{Name: "atrinik_plugin_failures_total", Help: "Native extension failures", Unit: "failures", Kind: Counter, Labels: map[string][]string{"kind": {"compiled-content", "native-handler"}}},
		{Name: "atrinik_connected_clients", Help: "Current connected clients", Unit: "clients", Kind: Gauge},
		{Name: "atrinik_playing_clients", Help: "Current playing clients", Unit: "clients", Kind: Gauge},
		{Name: "atrinik_loaded_maps", Help: "Current loaded maps", Unit: "maps", Kind: Gauge},
		{Name: "atrinik_active_objects", Help: "Current active objects", Unit: "objects", Kind: Gauge},
		{Name: "atrinik_queue_depth", Help: "Current bounded queue depth", Unit: "commands", Kind: Gauge, Labels: map[string][]string{"queue": {"simulation", "storage", "telemetry"}}},
		{Name: "atrinik_queue_bytes", Help: "Current bounded queue bytes", Unit: "bytes", Kind: Gauge, Labels: map[string][]string{"queue": {"simulation", "storage", "telemetry"}}},
		{Name: "atrinik_memory_pool_bytes", Help: "Current bounded memory pool bytes", Unit: "bytes", Kind: Gauge, Labels: map[string][]string{"pool": {"packet", "object", "content"}}},
		{Name: "atrinik_creatures_awake", Help: "Creatures near players, by whether they are after somebody", Unit: "creatures", Kind: Gauge, Labels: map[string][]string{"kind": {"calm", "hunting"}}},
		{Name: "atrinik_path_searches_total", Help: "Searches for the way of a creature", Unit: "searches", Kind: Counter},
		{Name: "atrinik_path_places_total", Help: "Places that searches for a way looked at", Unit: "places", Kind: Counter},
		{Name: "atrinik_path_searches_waited_total", Help: "Times that a search was left for the next tick", Unit: "searches", Kind: Counter},
		{Name: "atrinik_tick_seconds", Help: "How long a tick of the game and its parts took", Unit: "seconds", Kind: Histogram, Labels: map[string][]string{"part": {"weather", "walking", "fights", "creatures", "paths", "items", "telling", "saving", "all"}}, Buckets: []float64{0.0001, 0.00025, 0.001, 0.005, 0.01, 0.025, 0.05, 0.1}},
		{Name: "atrinik_operation_seconds", Help: "Bounded operation duration", Unit: "seconds", Kind: Histogram, Labels: map[string][]string{"operation": {"packet", "map-load", "save", "content-handler", "password-check"}}, Buckets: []float64{0.001, 0.01, 0.1, 1, 5}},
	}
}

// DefaultRegistry registers the complete M1 operational surface.
func DefaultRegistry() *Registry {
	registry, err := NewRegistry(defaultDescriptors())
	if err != nil {
		panic(err)
	}
	return registry
}

// AddCounter adds delta and saturates rather than wrapping at uint64 overflow.
func (registry *Registry) AddCounter(name string, delta uint64, labels map[string]string) error {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	metric, err := registry.counter(name, labels)
	if err != nil {
		return err
	}
	metric.add(delta)
	return nil
}

func (registry *Registry) counter(name string, labels map[string]string) (*series, error) {
	_, key, err := registry.resolve(name, Counter, labels)
	if err != nil {
		return nil, err
	}
	return registry.getSeries(key, 0)
}

// Count is one counter with its labels. Adding to it is cheap and waits for
// nobody, so it suits what happens many thousand times a second.
type Count struct{ series *series }

// Count finds a counter once, for adding to it often.
func (registry *Registry) Count(name string, labels map[string]string) (Count, error) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	metric, err := registry.counter(name, labels)
	return Count{metric}, err
}

// Add is AddCounter. The zero Count counts nothing.
func (count Count) Add(delta uint64) {
	if count.series != nil {
		count.series.add(delta)
	}
}

func (metric *series) add(delta uint64) {
	for {
		value := atomic.LoadUint64(&metric.value)
		if atomic.CompareAndSwapUint64(&metric.value, value, saturatingAdd(value, delta)) {
			return
		}
	}
}

// SetGauge updates one bounded registered gauge.
func (registry *Registry) SetGauge(name string, value uint64, labels map[string]string) error {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	_, key, err := registry.resolve(name, Gauge, labels)
	if err != nil {
		return err
	}
	metric, err := registry.getSeries(key, 0)
	if err != nil {
		return err
	}
	atomic.StoreUint64(&metric.value, value)
	return nil
}

// Observe records one finite non-negative duration/value.
func (registry *Registry) Observe(name string, value float64, labels map[string]string) error {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return errors.New("histogram observation must be finite and non-negative")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	descriptor, key, err := registry.resolve(name, Histogram, labels)
	if err != nil {
		return err
	}
	metric, err := registry.getSeries(key, len(descriptor.Buckets)+1)
	if err != nil {
		return err
	}
	for index, bound := range descriptor.Buckets {
		if value <= bound {
			metric.buckets[index] = saturatingAdd(metric.buckets[index], 1)
		}
	}
	metric.buckets[len(metric.buckets)-1] = saturatingAdd(metric.buckets[len(metric.buckets)-1], 1)
	if metric.sum > math.MaxFloat64-value {
		metric.sum = math.MaxFloat64
	} else {
		metric.sum += value
	}
	metric.count = saturatingAdd(metric.count, 1)
	return nil
}

func (registry *Registry) resolve(name string, kind MetricKind, labels map[string]string) (Descriptor, string, error) {
	descriptor, found := registry.descriptors[name]
	if !found || descriptor.Kind != kind {
		return Descriptor{}, "", errors.New("metric is not registered for this operation")
	}
	if len(labels) != len(descriptor.Labels) {
		return Descriptor{}, "", errors.New("metric labels differ from descriptor")
	}
	names := make([]string, 0, len(labels))
	for label, value := range labels {
		allowed, found := descriptor.Labels[label]
		if !found || !contains(allowed, value) {
			return Descriptor{}, "", errors.New("metric label value is not allowlisted")
		}
		names = append(names, label)
	}
	sort.Strings(names)
	parts := []string{name}
	for _, label := range names {
		parts = append(parts, label+"="+labels[label])
	}
	return descriptor, strings.Join(parts, "\x00"), nil
}

func (registry *Registry) getSeries(key string, bucketCount int) (*series, error) {
	if metric := registry.series[key]; metric != nil {
		return metric, nil
	}
	if len(registry.series) >= maxMetricSeries {
		return nil, errors.New("metric series limit reached")
	}
	metric := &series{buckets: make([]uint64, bucketCount)}
	registry.series[key] = metric
	return metric, nil
}

// OpenMetrics returns a stable bounded text snapshot for a sidecar/local exporter.
func (registry *Registry) OpenMetrics(maximumBytes int) ([]byte, error) {
	if maximumBytes < 1 || maximumBytes > 1_048_576 {
		return nil, errors.New("snapshot byte budget is outside supported bounds")
	}
	registry.mu.RLock()
	keys := make([]string, 0, len(registry.series))
	for key := range registry.series {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	descriptors := make(map[string]Descriptor, len(registry.descriptors))
	for name, descriptor := range registry.descriptors {
		descriptors[name] = descriptor
	}
	seriesSnapshot := make(map[string]series, len(keys))
	for _, key := range keys {
		current := registry.series[key]
		seriesSnapshot[key] = series{value: atomic.LoadUint64(&current.value), buckets: append([]uint64(nil), current.buckets...), sum: current.sum, count: current.count}
	}
	registry.mu.RUnlock()

	var output strings.Builder
	emittedMetadata := make(map[string]struct{})
	for _, key := range keys {
		parts := strings.Split(key, "\x00")
		name := parts[0]
		metric := seriesSnapshot[key]
		descriptor := descriptors[name]
		if _, emitted := emittedMetadata[name]; !emitted {
			fmt.Fprintf(&output, "# HELP %s %s\n# TYPE %s %s\n# UNIT %s %s\n", name, descriptor.Help, name, descriptor.Kind, name, descriptor.Unit)
			emittedMetadata[name] = struct{}{}
		}
		labels := formatLabels(parts[1:])
		if descriptor.Kind == Histogram {
			for index, count := range metric.buckets {
				bound := "+Inf"
				if index < len(descriptor.Buckets) {
					bound = strconv.FormatFloat(descriptor.Buckets[index], 'g', -1, 64)
				}
				fmt.Fprintf(&output, "%s_bucket%s %d\n", name, appendLabel(labels, "le", bound), count)
			}
			fmt.Fprintf(&output, "%s_sum%s %g\n%s_count%s %d\n", name, labels, metric.sum, name, labels, metric.count)
		} else {
			fmt.Fprintf(&output, "%s%s %d\n", name, labels, metric.value)
		}
		if output.Len() > maximumBytes {
			return nil, errors.New("metric snapshot exceeds byte budget")
		}
	}
	output.WriteString("# EOF\n")
	if output.Len() > maximumBytes {
		return nil, errors.New("metric snapshot exceeds byte budget")
	}
	return []byte(output.String()), nil
}

func saturatingAdd(value, delta uint64) uint64 {
	if math.MaxUint64-value < delta {
		return math.MaxUint64
	}
	return value + delta
}

func contains(values []string, candidate string) bool {
	for _, value := range values {
		if value == candidate {
			return true
		}
	}
	return false
}

func formatLabels(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	formatted := make([]string, 0, len(parts))
	for _, part := range parts {
		name, value, _ := strings.Cut(part, "=")
		formatted = append(formatted, name+`="`+value+`"`)
	}
	return "{" + strings.Join(formatted, ",") + "}"
}

func appendLabel(existing, name, value string) string {
	label := name + `="` + value + `"`
	if existing == "" {
		return "{" + label + "}"
	}
	return strings.TrimSuffix(existing, "}") + "," + label + "}"
}
