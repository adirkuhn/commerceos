package recognize

func certain[T any](v T) Value[T]   { return Value[T]{V: v, Found: true, Confidence: Certain} }
func uncertain[T any](v T) Value[T] { return Value[T]{V: v, Found: true, Confidence: Uncertain} }
