package lang

func init() {
	for zh, english := range map[string]string{
		"止损|标":   "Stop",
		"收益 %sR": "Reward %sR",
		"风险 1R":  "Risk 1R",
		"T1(估)":  "T1 (est.)",
		"T2(估)":  "T2 (est.)",
		"支撑|标":   "Support",
		"支撑(估)":  "Support (est.)",
		"阻力|标":   "Resistance",
		"阻力(估)":  "Resistance (est.)",
	} {
		en[zh] = english
	}
}
