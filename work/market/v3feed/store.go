package v3feed

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
)

const MaxCheckpointBytes = 16 << 20
const checkpointName = "v3-checkpoint-v1.json"

var ErrCheckpoint = errors.New("invalid V3 checkpoint record")
var ErrGeneration = errors.New("V3 analysis generation exhausted")
var ErrStaleAnalysis = errors.New("V3 analysis generation is not publishable")

// State couples the exact input and cursor to the analysis generation.
// Epoch distinguishes newly initialized stores. Generation is monotone
// within that epoch; it is not a historical event timestamp.
type State struct {
	Epoch       string     `json:"epoch"`
	Generation  uint64     `json:"generation"`
	NeedsResync bool       `json:"needs_resync"`
	Checkpoint  Checkpoint `json:"checkpoint"`
}

// AnalysisIdentity is a necessary (not sufficient) guard for publishing a
// derived analysis. The engine must separately bind its configuration/build.
type AnalysisIdentity struct {
	Epoch      string
	Generation uint64
}

func (s State) AnalysisIdentity() (AnalysisIdentity, bool) {
	if s.NeedsResync || !hexID(s.Epoch, 16) || s.Generation == 0 {
		return AnalysisIdentity{}, false
	}
	return AnalysisIdentity{s.Epoch, s.Generation}, true
}

type StepResult struct {
	State       State
	More        bool
	Invalidated bool
}

type checkpointRecord struct {
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
	Payload []byte `json:"payload"`
}

// Store owns one trusted private existing directory for one fixed dataset
// and range. One Store instance/process must exclusively own that directory.
// The mutex serializes in-process load, network consumption and adoption.
// It is not a cross-process lock or a general-purpose historical archive.
type Store struct {
	mu      sync.Mutex
	ready   bool // only a successful consumption admits publication in this instance
	projection ProjectionIdentity // explicitly selected current factor/input
	path    string
	dataset Dataset
	want    Interval
	maxBars int
}

func OpenStore(dir string, d Dataset, want Interval, maxBars int) (*Store, error) {
	if dir == "" || !d.valid() || !want.valid() || maxBars < 1 || maxBars > 10000 {
		return nil, ErrInvalid
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, ErrCheckpoint
	}
	if _,err=os.Lstat(filepath.Join(abs,journalName));err==nil{return nil,ErrJournal}else if !errors.Is(err,os.ErrNotExist){return nil,err}
	return &Store{path: filepath.Join(abs, checkpointName), dataset: d, want: want, maxBars: maxBars}, nil
}

func (s *Store) validate(v State) error {
	if !hexID(v.Epoch, 16) || v.Generation == 0 || v.Checkpoint.Dataset != s.dataset || v.Checkpoint.Interval != s.want {
		return ErrCheckpoint
	}
	if err := v.Checkpoint.validate(s.maxBars); err != nil {
		return fmt.Errorf("%w: %v", ErrCheckpoint, err)
	}
	return nil
}

func digest(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func decodeExact(raw []byte, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}

// Load never treats corruption, a foreign dataset, or an unreadable file as
// a new store. Returned rows and nullable fields are independent copies.
func (s *Store) Load(ctx context.Context) (State, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(ctx)
}

func (s *Store) load(ctx context.Context) (State, bool, error) {
	if err := ctx.Err(); err != nil {
		return State{}, false, err
	}
	st, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxCheckpointBytes {
		return State{}, false, ErrCheckpoint
	}
	f, err := os.Open(s.path)
	if err != nil {
		return State{}, false, err
	}
	defer f.Close()
	st, err = f.Stat()
	if err != nil {
		return State{}, false, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxCheckpointBytes {
		return State{}, false, ErrCheckpoint
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxCheckpointBytes+1))
	if err != nil {
		return State{}, false, err
	}
	var r checkpointRecord
	var v State
	if len(raw) > MaxCheckpointBytes || !decodeExact(raw, &r) || r.Version != 1 ||
		len(r.Payload) == 0 || digest(r.Payload) != r.SHA256 || !decodeExact(r.Payload, &v) {
		return State{}, false, ErrCheckpoint
	}
	if err := s.validate(v); err != nil {
		return State{}, false, err
	}
	if err := ctx.Err(); err != nil {
		return State{}, false, err
	}
	return v, true, nil
}

// save syncs and closes one temporary file before rename. It does not promise
// directory fsync or crash-atomic replacement on every OS/filesystem.
func (s *Store) save(ctx context.Context, v State) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.validate(v); err != nil {
		return err
	}
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(checkpointRecord{1, digest(payload), payload})
	if err != nil {
		return err
	}
	if len(raw) > MaxCheckpointBytes {
		return ErrLimit
	}
	st, err := os.Lstat(s.path)
	if err == nil && !st.Mode().IsRegular() {
		return ErrCheckpoint
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".v3-checkpoint-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.Write(raw); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	// Do not check cancellation after a successful rename: the commit happened.
	return os.Rename(f.Name(), s.path)
}

func newEpoch() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func advance(v *State) error {
	if v.Generation == math.MaxUint64 {
		return ErrGeneration
	}
	v.Generation++
	return nil
}

// Step performs a single bounded operation. A missing store is initialized
// by Load; replace explicitly authorizes a full snapshot replacement. Otherwise
// Poll resumes the last saved cursor. Save must succeed before any replacement
// is returned. No implicit retry or provider refresh is permitted.
//
// A 409 from Poll persists a resync-required marker and invalidates analysis
// before returning ErrResync. Subsequent calls require explicit replacement.
// On ANY error, stop publishing analysis and reload before further decisions.
// No ACK is sent by this HTTP polling stage.
func (s *Store) Step(ctx context.Context, c *Client, replace bool) (StepResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ready = false
	if c == nil || c.maxBars != s.maxBars {
		return StepResult{}, ErrInvalid
	}
	prior, exists, err := s.load(ctx)
	if err != nil {
		return StepResult{}, err
	}
	if !exists || replace {
		p, err := c.Load(ctx, s.dataset, s.want)
		if err != nil {
			return StepResult{}, err
		}
		next := prior
		if exists {
			if err = advance(&next); err != nil {
				return StepResult{}, err
			}
		} else {
			next.Epoch, err = newEpoch()
			if err != nil {
				return StepResult{}, err
			}
			next.Generation = 1
		}
		next.Checkpoint, next.NeedsResync = p, false
		if err = s.save(ctx, next); err != nil {
			return StepResult{}, err
		}
		s.ready = true
		return StepResult{State: next, Invalidated: true}, nil
	}
	if prior.NeedsResync {
		return StepResult{}, ErrResync
	}
	u, err := c.Poll(ctx, prior.Checkpoint)
	if errors.Is(err, ErrResync) {
		return StepResult{}, s.markResync(ctx, prior)
	}
	if err != nil {
		return StepResult{}, err
	}
	next := prior
	next.Checkpoint = u.Checkpoint
	if u.Invalidate {
		if err = advance(&next); err != nil {
			return StepResult{}, err
		}
	}
	if next.Checkpoint.Cursor != prior.Checkpoint.Cursor || u.Invalidate {
		if err = s.save(ctx, next); err != nil {
			return StepResult{}, err
		}
	}
	s.ready = true
	return StepResult{State: next, More: u.More, Invalidated: u.Invalidate}, nil
}

// PublishIfCurrent serializes the final publication check with Step. A new
// Store instance must first complete a successful Step, even on reopen.
// The callback must perform the actual synchronous publication and must not
// reenter Store, enqueue a later unchecked publication, or perform long work.
// Engine build/config and exact derived input binding remain caller duties.
func (s *Store) PublishIfCurrent(ctx context.Context, want AnalysisIdentity, publish func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || publish == nil {
		return ErrStaleAnalysis
	}
	v, exists, err := s.load(ctx)
	if err != nil {
		s.ready = false
		return err
	}
	actual, ok := v.AnalysisIdentity()
	if !exists || !ok || actual != want {
		return ErrStaleAnalysis
	}
	return publish()
}

func (s *Store) markResync(ctx context.Context, prior State) error {
	if prior.NeedsResync {
		return ErrResync
	}
	if err := advance(&prior); err != nil {
		return errors.Join(ErrResync, err)
	}
	prior.NeedsResync = true
	if err := s.save(ctx, prior); err != nil {
		return errors.Join(ErrResync, err)
	}
	return ErrResync
}
