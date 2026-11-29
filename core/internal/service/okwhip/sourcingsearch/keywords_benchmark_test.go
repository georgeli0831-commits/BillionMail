package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"strings"
	"testing"
)

func BenchmarkBoundedFuzzyRecord(b *testing.B) {
	r := sample()
	for index := 0; index < 5; index++ {
		r.evidence = append(r.evidence, fact("additional", strings.Repeat(strings.Repeat("a", 98)+"ab ", 19), int64(index+1)))
	}
	f := filters()
	for index := 0; index < 20; index++ {
		keyword := sourcing.Keyword{Term: strings.Repeat("a", 98) + string(rune('c'+index)) + "z", Match: "fuzzy"}
		f.IncludeAll = append(f.IncludeAll, keyword)
		f.IncludeAny = append(f.IncludeAny, keyword)
		f.Exclude = append(f.Exclude, keyword)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		_ = evaluate(r, f, nil)
	}
}
