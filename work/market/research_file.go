package market

import (
	"io"
	"os"
	"time"
)

// LoadResearchFeed reads an explicit trusted local regular file, bounded before
// decoding. The pin must be supplied independently of the file contents.
func LoadResearchFeed(path string, pin ResearchFeedPin, asOf time.Time) (*ResearchFeed, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchBundle {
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
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxResearchBundle {
		return nil, ErrResearchBundle
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxResearchBundle+1))
	if err != nil {
		return nil, err
	}
	return NewResearchFeed(raw, pin, asOf)
}
