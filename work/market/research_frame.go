package market

import "time"

// ResearchIdentity binds the entire sealed display input, including its
// registration cutoff. It is not a live-feed cache key.
type ResearchIdentity struct {
	Pin      ResearchFeedPin
	InputID  string
	Start    int64
	End      int64
	AsOf     int64
	SavedAt  int64
	Coverage string
}

// ResearchFrame is an independent copy of a complete supplied display bundle.
// CloseAt is 0 when unknown, not an inferred bar boundary. KnownAt is the
// local availability cutoff; all rows become available no earlier than SavedAt.
type ResearchFrame struct {
	Identity ResearchIdentity
	Bars     []Bar
	CloseAt  []int64
	KnownAt  []int64
}

// Frame never slices by bar open time. This is a retrospective view of one
// archive, not a sequence of historically observed inputs.
func (f *ResearchFeed) Frame(asOf time.Time) (ResearchFrame, error) {
	if f == nil || f.bundle.SavedAt <= 0 || asOf.UnixMilli() < f.bundle.SavedAt {
		return ResearchFrame{}, ErrResearchUnavailable
	}
	v := f.bundle
	out := ResearchFrame{
		Identity: ResearchIdentity{Pin: f.pin, InputID: v.InputID, Start: v.Interval.Start, End: v.Interval.End, AsOf: v.AsOf, SavedAt: v.SavedAt, Coverage: v.Coverage},
		Bars:     append([]Bar{}, f.bars...), CloseAt: make([]int64, len(v.Rows)), KnownAt: make([]int64, len(v.Rows)),
	}
	for i, row := range v.Rows {
		if row.Bar.CloseAt != nil {
			out.CloseAt[i] = *row.Bar.CloseAt
		}
		out.KnownAt[i] = max(row.KnownAt, v.SavedAt)
	}
	return out, nil
}
