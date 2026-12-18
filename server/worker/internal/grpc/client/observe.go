package grpcclient

import (
	"context"
	"errors"
	"io"
	"path"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/imrishabk/chimera/services/worker/internal/metrics"
	"github.com/imrishabk/chimera/services/worker/internal/reqctx"
)

// requestIDKey is the metadata key AI Core binds to its structured logs.
const requestIDKey = "x-request-id"

func withRequestID(ctx context.Context) context.Context {
	if id := reqctx.ID(ctx); id != "" {
		return metadata.AppendToOutgoingContext(ctx, requestIDKey, id)
	}
	return ctx
}

// shortMethod turns "/ai_core.v1.AIService/ChatStream" into "ChatStream".
func shortMethod(fullMethod string) string { return path.Base(fullMethod) }

func record(method string, start time.Time, err error) {
	code := status.Code(err).String()
	metrics.GRPCRequests.WithLabelValues(method, code).Inc()
	metrics.GRPCDuration.WithLabelValues(method).Observe(time.Since(start).Seconds())
}

func observeUnaryInterceptor() grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		start := time.Now()
		err := invoker(withRequestID(ctx), method, req, reply, cc, opts...)
		record(shortMethod(method), start, err)
		return err
	}
}

func observeStreamInterceptor() grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		start := time.Now()
		name := shortMethod(method)
		stream, err := streamer(withRequestID(ctx), desc, cc, method, opts...)
		if err != nil {
			record(name, start, err)
			return nil, err
		}
		return &observedStream{ClientStream: stream, method: name, start: start}, nil
	}
}

// observedStream records the call once, when the stream ends (EOF or error).
type observedStream struct {
	grpc.ClientStream
	method string
	start  time.Time
	once   sync.Once
}

func (s *observedStream) RecvMsg(m any) error {
	err := s.ClientStream.RecvMsg(m)
	if err != nil {
		final := err
		if errors.Is(err, io.EOF) {
			final = nil
		}
		s.once.Do(func() { record(s.method, s.start, final) })
	}
	return err
}
