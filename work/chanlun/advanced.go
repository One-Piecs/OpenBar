package chanlun

// Advanced contracts are separate from the Legacy Chart, Leg and Zone
// layouts. No analysis is exposed in M0; no zero result is advertised as ready.
type LegRef struct {
	ID, Level string
	From, To, Known int
}

type ZoneMeta struct {
	ID, Level, Mode string
	FirstLeg, LastLeg LegRef
	Enter, Exit *LegRef
	MemberIDs []string
	ZG, ZD, GG, DD float64
	FormedKnown, UpdatedKnown int
	ClosedKnown *int
	State string
}

// For an unconfirmed BSP ConfirmedIndex is -1 and ConfirmedAt is zero.
// EndAt is the raw bar open label; KnownAt/ConfirmedAt are availability times.
type BSP struct {
	ID, Type, Side, Variant string
	LegID, ZoneID, RelatedBSP string
	Price float64
	EndIndex, KnownIndex, ConfirmedIndex int
	EndAt, KnownAt, ConfirmedAt int64
	Status, MetricName string
	Ratio *float64
}

// AdvancedResult is a display-only snapshot, never assigned to the original
// series structure/bias/divergence state. Producer added in later stages.
type AdvancedResult struct {
	Identity AlgorithmIdentity
	Chart Chart
	Zones []ZoneMeta
	BSPs []BSP
	Status string
	AsOf int64
	InputFingerprint string
	Diagnostic string
}
