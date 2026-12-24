package main

import (
	"slices"
	"strings"

	"candle/lang"
	"candle/pine"
)

// FibAlgo's eight open-source indicators, ported to Pine scripts OpenBar
// runs (indicators/fibalgo_*.pine, MPL-2.0 © FibAlgo). They list under a
// section of their own; their words are Chinese in the scripts and English
// in lang/en_fibalgo.go.

const fibalgoCategory = "FibAlgo"

func init() {
	categories = append(categories, fibalgoCategory)
	// Nested golden rectangles.
	indPageIcons[fibalgoCategory] = svg("<rect x='2.5' y='2.5' width='11' height='11' rx='1'/><path d='M9.3 2.5v11M2.5 9.3h6.8M6.8 9.3v4.2'/>")
}

// isFibAlgo is whether key is one of the FibAlgo scripts.
func isFibAlgo(key string) bool { return strings.HasPrefix(key, "fibalgo_") }

func kindDisplayName(kind *indKind) string {
	if kind == nil {
		return ""
	}
	if isFibAlgo(kind.key) {
		return lang.T(kind.short)
	}
	return kind.short
}

// fibalgoLabelText is a FibAlgo script's labels with their text in the
// language shown; other scripts' labels as they are.
func fibalgoLabelText(kind string, labels []pine.Label) []pine.Label {
	if !isFibAlgo(kind) {
		return labels
	}
	out := slices.Clone(labels) // the machine's own labels stay as the script wrote them
	for i := range out {
		out[i].Text = lang.T(out[i].Text)
	}
	return out
}

// fibalgoBoxText is fibalgoLabelText for the text of a script's boxes.
func fibalgoBoxText(kind string, boxes []pine.Box) []pine.Box {
	if !isFibAlgo(kind) {
		return boxes
	}
	out := slices.Clone(boxes)
	for i := range out {
		out[i].Text = lang.T(out[i].Text)
	}
	return out
}
