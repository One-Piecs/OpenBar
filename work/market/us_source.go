package market

// USSource selects the provider for US stocks only.
type USSource string

const (
	USAuto USSource = "" // Yahoo, and Sina while it does not answer
	USSina USSource = "sina"
)

func (s USSource) Normalized() USSource {
	if s == USSina {
		return s
	}
	return USAuto
}
