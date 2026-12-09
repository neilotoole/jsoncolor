package jsoncolor

import "testing"

// BenchmarkCodeUnmarshalAny decodes the CodeUnmarshal input into an
// interface{}, where each value nested in another was once parsed again.
func BenchmarkCodeUnmarshalAny(b *testing.B) {
	b.ReportAllocs()
	if codeJSON == nil {
		b.StopTimer()
		codeInit()
		b.StartTimer()
	}
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			var v any
			if err := Unmarshal(codeJSON, &v); err != nil {
				b.Fatal("Unmarshal:", err)
			}
		}
	})
	b.SetBytes(int64(len(codeJSON)))
}
