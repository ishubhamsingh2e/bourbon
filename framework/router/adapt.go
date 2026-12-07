package router

// Chain compiles a sequence of middleware handlers into a single reusable middleware.
func Chain[H any](middlewares ...MiddlewareFunc[H]) MiddlewareFunc[H] {
	return func(final H) H {
		wrapped := final
		for i := len(middlewares) - 1; i >= 0; i-- {
			wrapped = middlewares[i](wrapped)
		}
		return wrapped
	}
}
