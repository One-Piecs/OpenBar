package main

import "slices"

func migrateChanKinds(s *settings, legacyFork bool) {
	isFork := func(params []float64) bool {
		if len(params) == 0 {
			return legacyFork
		}
		// The native indicator starts with the new/old stroke selector.
		// The upstream script starts with a minimum stroke gap of 3 or more.
		return params[0] == 0 || params[0] == 1
	}
	migrateIndicators := func(indicators []indicator) {
		for i := range indicators {
			ind := &indicators[i]
			if ind.Kind == "chan" && isFork(ind.Params) {
				ind.Kind = forkChanKind
			}
		}
	}
	migrateCharts := func(charts []chartSettings) {
		for i := range charts {
			migrateIndicators(charts[i].Indicators)
		}
	}
	migrateCharts(s.Charts)
	for i := range s.Tabs {
		migrateCharts(s.Tabs[i].Charts)
	}
	for i := range s.Workspaces {
		migrateCharts(s.Workspaces[i].Charts)
	}
	for i := range s.Templates {
		migrateIndicators(s.Templates[i].Indicators)
	}
	for i := range s.Alerts {
		al := &s.Alerts[i]
		if al.IndKind == "chan" && isFork(decodeIndParams(al.IndParams)) {
			al.IndKind = forkChanKind
		}
	}
	if pos := slices.Index(s.FavKinds, "chan"); legacyFork && pos >= 0 {
		s.FavKinds[pos] = forkChanKind
	}
	s.ChanKindsMigrated = true
}
