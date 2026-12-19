package grpcx

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Rule maps a domain error to a gRPC status code.
type Rule struct {
	Target error
	Code   codes.Code
}

// Error converts a domain error to a gRPC status error. Errors that already
// are statuses pass through. Deadlines and cancellations keep their codes.
// Anything unmatched becomes INTERNAL with a generic message, so internal
// details never reach callers.
func Error(err error, rules ...Rule) error {
	if err == nil {
		return nil
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	for _, r := range rules {
		if errors.Is(err, r.Target) {
			return status.Error(r.Code, r.Target.Error())
		}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	}
	slog.Error("unmapped error in gRPC handler", "err", err)
	return status.Error(codes.Internal, "internal error")
}

// Code returns the gRPC code of err, or codes.OK for nil. Non-status errors
// are UNKNOWN.
func Code(err error) codes.Code { return status.Code(err) }

// InvalidArgument is shorthand for a status error the caller caused.
func InvalidArgument(msg string) error { return status.Error(codes.InvalidArgument, msg) }

// Domain is the client-side inverse of Error: when the status carries a
// rule's message, it returns the original domain error so callers can use
// errors.Is. Other errors are returned unchanged.
func Domain(err error, rules ...Rule) error {
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	for _, r := range rules {
		if st.Code() == r.Code && st.Message() == r.Target.Error() {
			return r.Target
		}
	}
	return err
}

// Unauthenticated is shorthand for a call without a caller identity.
func Unauthenticated(msg string) error { return status.Error(codes.Unauthenticated, msg) }
