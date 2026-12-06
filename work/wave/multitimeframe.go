package wave

import (
	"fmt"
	"slices"
)

type rootRequirement struct {
	minBars   int
	minPivots int
	nextLevel Degree
	reason    string
}

var rootRequirements = map[Degree]rootRequirement{
	Degree3M: {minBars: 20, minPivots: 6, nextLevel: Degree1M, reason: "季线样本不足"},
	Degree1M: {minBars: 18, minPivots: 4, nextLevel: Degree1W, reason: "上市时间较短，月线暂不参考"},
	Degree1W: {minBars: 18, minPivots: 4, nextLevel: Degree1D, reason: "上市时间较短，周线暂不参考"},
}

// ExperimentalIntradayMinimums documents minimum bars required for sub-hour degrees
// when EnableIntradayExt is turned on explicitly.
const ExperimentalIntradayMinBars = 40

// DegreesFor returns the ordered list of degrees evaluated for the given intraday availability & config.
func DegreesFor(intraday bool, cfg Config) []Degree {
	var out []Degree
	for _, d := range cfg.Degrees {
		if d.IsHourly() && !intraday {
			continue
		}
		if !cfg.EnableIntradayExt && slices.Contains(IntradayExtensionDegrees, d) {
			continue
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		if intraday {
			return slices.Clone(StandardDegrees)
		}
		return slices.Clone(DailyDegrees)
	}
	return out
}

func checkRootInsufficiency(level Degree, closedBars int, det Detection) (bool, Degree, string, string) {
	req, ok := rootRequirements[level]
	if !ok {
		return false, "", "", ""
	}
	pivots := len(det.Pivots)
	if closedBars >= req.minBars && pivots >= req.minPivots {
		return false, "", "", ""
	}
	nextName := req.nextLevel.NameCN()
	msg := fmt.Sprintf("%s（%d 根已收盘、%d 个确认拐点），以%s为最高级。", req.reason, closedBars, pivots, nextName)
	return true, req.nextLevel, msg, "先从" + nextName + "开始看。"
}
