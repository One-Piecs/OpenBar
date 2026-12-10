package chanlun

import "math"

// Wilson95 is a descriptive binomial confidence interval, not a forecast
// probability. Zero samples have the uninformative [0,1] interval.
func Wilson95(success,total int)(low,high float64){
	if total<=0||success<0||success>total{return 0,1}
	const z=1.96
	n:=float64(total)
	p:=float64(success)/n
	den:=1+z*z/n
	center:=(p+z*z/(2*n))/den
	margin:=z*math.Sqrt(p*(1-p)/n+z*z/(4*n*n))/den
	return max(0,center-margin),min(1,center+margin)
}
