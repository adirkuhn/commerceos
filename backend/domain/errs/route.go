package errs

// Answers for a request no route takes (#250), so it gets the same
// envelope and a translatable code like every other refusal.
var (
	// ErrRouteNotFound: no route serves this path.
	ErrRouteNotFound = New("NOT_FOUND", "no such route")
	// ErrMethodNotAllowed: the path is served, but not with this method.
	ErrMethodNotAllowed = New("METHOD_NOT_ALLOWED", "method not allowed for this route")
)
