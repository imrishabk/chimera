package grpcclient

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestMetadataAuthHeaderKey(t *testing.T) {
	if MetadataAuthHeader != "authorization" {
		t.Fatalf("metadata key = %q, want %q", MetadataAuthHeader, "authorization")
	}
}

func TestUnaryAuthInterceptorAddsBearerSecret(t *testing.T) {
	var got metadata.MD
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		got, _ = metadata.FromOutgoingContext(ctx)
		return nil
	}
	interceptor := authUnaryInterceptor("s3cret")
	if err := interceptor(context.Background(), "/ai_core.v1.AIService/Health", nil, nil, nil, invoker); err != nil {
		t.Fatal(err)
	}
	values := got.Get(MetadataAuthHeader)
	if len(values) != 1 || values[0] != "Bearer s3cret" {
		t.Fatalf("authorization metadata = %v", values)
	}
}

func TestUnaryAuthInterceptorEmptySecretSendsNothing(t *testing.T) {
	var got metadata.MD
	invoker := func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
		got, _ = metadata.FromOutgoingContext(ctx)
		return nil
	}
	if err := authUnaryInterceptor("")(context.Background(), "/m", nil, nil, nil, invoker); err != nil {
		t.Fatal(err)
	}
	if vals := got.Get(MetadataAuthHeader); len(vals) != 0 {
		t.Fatalf("unexpected metadata: %v", vals)
	}
}

func TestStreamAuthInterceptorAddsBearerSecret(t *testing.T) {
	var got metadata.MD
	streamer := func(ctx context.Context, _ *grpc.StreamDesc, _ *grpc.ClientConn, _ string, _ ...grpc.CallOption) (grpc.ClientStream, error) {
		got, _ = metadata.FromOutgoingContext(ctx)
		return nil, nil
	}
	_, err := authStreamInterceptor("stream-secret")(
		context.Background(), &grpc.StreamDesc{}, nil, "/ai_core.v1.AIService/ChatStream", streamer,
	)
	if err != nil {
		t.Fatal(err)
	}
	values := got.Get(MetadataAuthHeader)
	if len(values) != 1 || values[0] != "Bearer stream-secret" {
		t.Fatalf("authorization metadata = %v", values)
	}
}
