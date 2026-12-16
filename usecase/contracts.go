package usecase

import "context"

// Command models a state-changing application behavior with typed input/output.
type Command[In any, Out any] interface {
	Execute(ctx context.Context, in In) (Out, error)
}

// Query models a read-oriented application behavior with typed input/output.
type Query[In any, Out any] interface {
	Execute(ctx context.Context, in In) (Out, error)
}

// Action models a state-changing application behavior that returns no value.
type Action[In any] interface {
	Execute(ctx context.Context, in In) error
}
