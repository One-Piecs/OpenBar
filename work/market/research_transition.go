package market

// ResearchTransition validates successive whole-view replacements in one
// retrospective timeline. Both identities must come from validated Frames.
// It never authorizes using the newer snapshot at the older cutoff.
func ResearchTransition(previous, next ResearchIdentity) (string, error) {
	if previous.SavedAt <= 0 || next.SavedAt <= previous.SavedAt || next.AsOf < previous.AsOf || previous.Pin.Symbol != next.Pin.Symbol || previous.Pin.Scope != next.Pin.Scope || previous.Start != next.Start || previous.End != next.End {
		return "", ErrResearchUnavailable
	}
	if previous.Pin.Basis != next.Pin.Basis {
		return "basis_replacement", nil
	}
	return "archive_replacement", nil
}
