package market

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
)

const maxResearchAudit = 64 << 10

type researchAuditPin struct {
	DatabaseID  string `json:"database_id"`
	DatasetHash string `json:"dataset_hash"`
	EventID     int64  `json:"event_id"`
	CommitID    int64  `json:"commit_id"`
}
type researchAuditChanges struct {
	Added, Absent, Changed int
	FirstOpenAt            *int64 `json:"first_open_at"`
}
type researchAuditPlan struct {
	Action, Reason string
	From           int64
	InputID        string `json:"input_id"`
}
type researchAuditStep struct {
	DisplaySHA256 string `json:"display_sha256"`
	SnapshotID    string `json:"snapshot_id"`
	SavedAt       int64  `json:"saved_at"`
	AsOf          int64  `json:"as_of"`
	Dataset       researchDataset
	Interval      researchInterval
	RawPin        *researchAuditPin `json:"raw_pin"`
	Plan          researchAuditPlan
	Changes       *researchAuditChanges
}

// ResearchAudit is an independently pinned Hub v2 plan, not a signature or
// an independent verification of the underlying archive's source authority.
type ResearchAudit struct {
	digest string
	steps  []researchAuditStep
}

// ResearchAuditDecision describes the verified instruction. Execution always
// rebuilds the whole view, even if the Hub permits metadata-only adoption.
type ResearchAuditDecision struct {
	PlanSHA256 string `json:"plan_sha256"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	Executed   string `json:"executed"`
}

func LoadResearchAudit(path, digest string, count int) (*ResearchAudit, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchAudit {
		return nil, ErrResearchBundle
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchAudit {
		return nil, ErrResearchBundle
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxResearchAudit+1))
	if err != nil {
		return nil, err
	}
	return NewResearchAudit(raw, digest, count)
}
func NewResearchAudit(raw []byte, digest string, count int) (*ResearchAudit, error) {
	if len(raw) == 0 || len(raw) > maxResearchAudit || !researchHex(digest) || count < 1 || count > 16 {
		return nil, ErrResearchBundle
	}
	h := sha256.Sum256(raw)
	if hex.EncodeToString(h[:]) != digest {
		return nil, ErrResearchBundle
	}
	var v struct {
		Version int
		Steps   []researchAuditStep
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF || v.Version != 2 || len(v.Steps) != count {
		return nil, ErrResearchBundle
	}
	for i, s := range v.Steps {
		p := s.Plan
		if !researchHex(s.DisplaySHA256) || !researchHex(s.SnapshotID) || !researchHex(p.InputID) || s.Interval.Start < 0 || s.Interval.End <= s.Interval.Start || s.AsOf < s.Interval.End || s.SavedAt < s.AsOf {
			return nil, ErrResearchBundle
		}
		if i == 0 && (p.Action != "rebuild" || p.Reason != "initial") {
			return nil, ErrResearchBundle
		}
		switch p.Action {
		case "rebuild":
			if p.From != s.Interval.Start || (i > 0 && p.Reason != "identity_changed" && p.Reason != "database_changed" && p.Reason != "observations_changed") {
				return nil, ErrResearchBundle
			}
		case "unchanged":
			if p.From != 0 || p.Reason != "same_input" {
				return nil, ErrResearchBundle
			}
		case "metadata_only":
			if p.From != 0 || p.Reason != "pin_advanced" {
				return nil, ErrResearchBundle
			}
		default:
			return nil, ErrResearchBundle
		}
	}
	return &ResearchAudit{digest: digest, steps: v.Steps}, nil
}

// Match checks the exact opened display bytes and every shared input identity
// field. The raw pin is only available in the independently pinned Hub audit.
// Never use this result as evidence that an unobserved bar was absent.
func researchDatabaseID(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == s
}

func (a *ResearchAudit) Match(index int, f *ResearchFeed) (*ResearchAuditDecision, error) {
	if a == nil || f == nil || index < 0 || index >= len(a.steps) {
		return nil, ErrResearchBundle
	}
	s, v := a.steps[index], f.bundle
	if s.DisplaySHA256 != f.pin.SHA256 || s.SnapshotID != v.SnapshotID || s.Plan.InputID != v.InputID || s.Dataset != v.Dataset || s.Interval != v.Interval || s.AsOf != v.AsOf || s.SavedAt != v.SavedAt {
		return nil, ErrResearchBundle
	}
	if strings.HasPrefix(v.Dataset.Basis, "forward-factor-v1:") {
		p := s.RawPin
		if p == nil || !researchDatabaseID(p.DatabaseID) || !researchHex(p.DatasetHash) || p.EventID < 0 || p.CommitID < 0 || (p.EventID == 0) != (p.CommitID == 0) {
			return nil, ErrResearchBundle
		}
		for _, row := range v.Rows {
			if row.Origin.CommitID > p.CommitID {
				return nil, ErrResearchBundle
			}
		}
	} else if s.RawPin != nil {
		return nil, ErrResearchBundle
	}
	return &ResearchAuditDecision{PlanSHA256: a.digest, Action: s.Plan.Action, Reason: s.Plan.Reason, Executed: "full_rebuild"}, nil
}
