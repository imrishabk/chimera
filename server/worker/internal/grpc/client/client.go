package grpcclient

import (
	"context"
	"fmt"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
)

// maxMessageBytes matches the AI Core server-side limit (spec 08).
const maxMessageBytes = 16 * 1024 * 1024

// MetadataAuthHeader is the metadata key carrying the worker→AI Core shared
// secret. AI Core must accept `authorization: Bearer <AI_CORE_SHARED_SECRET>`.
const MetadataAuthHeader = "authorization"

type Client struct {
	conn   *grpc.ClientConn
	client aicorepb.AIServiceClient
}

func NewClient(addr string) (*Client, error) {
	if addr == "" {
		addr = "localhost:50051"
	}

	secret := os.Getenv("AI_CORE_SHARED_SECRET")

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(maxMessageBytes),
			grpc.MaxCallSendMsgSize(maxMessageBytes),
		),
	}
	// Observability first: request-ID propagation and call metrics apply
	// to every call, authenticated or not.
	opts = append(opts,
		grpc.WithChainUnaryInterceptor(observeUnaryInterceptor()),
		grpc.WithChainStreamInterceptor(observeStreamInterceptor()),
	)
	if secret != "" {
		opts = append(opts,
			grpc.WithChainUnaryInterceptor(authUnaryInterceptor(secret)),
			grpc.WithChainStreamInterceptor(authStreamInterceptor(secret)),
		)
	}

	conn, err := grpc.NewClient(addr, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to AI Core gRPC: %w", err)
	}
	return &Client{
		conn:   conn,
		client: aicorepb.NewAIServiceClient(conn),
	}, nil
}

func authUnaryInterceptor(secret string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, callOpts ...grpc.CallOption) error {
		return invoker(withAuthMetadata(ctx, secret), method, req, reply, cc, callOpts...)
	}
}

func authStreamInterceptor(secret string) grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, callOpts ...grpc.CallOption) (grpc.ClientStream, error) {
		return streamer(withAuthMetadata(ctx, secret), desc, cc, method, callOpts...)
	}
}

func withAuthMetadata(ctx context.Context, secret string) context.Context {
	if secret == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, MetadataAuthHeader, "Bearer "+secret)
}

// ChatOptions carries generation and grounding settings for a chat turn.
type ChatOptions struct {
	Temperature float32
	MaxTokens   int32
	// UseRAG asks AI Core to retrieve session evidence and cite it.
	UseRAG bool
	// RAGK is the number of passages to retrieve; 0 uses the server default.
	RAGK   int32
	Filter map[string]string
}

func chatRequest(sessionID string, messages []*aicorepb.Message, opts ChatOptions) *aicorepb.ChatRequest {
	return &aicorepb.ChatRequest{
		SessionId:   sessionID,
		Messages:    messages,
		Temperature: opts.Temperature,
		MaxTokens:   opts.MaxTokens,
		UseRag:      opts.UseRAG,
		RagK:        opts.RAGK,
		Filter:      opts.Filter,
	}
}

func (c *Client) Chat(ctx context.Context, sessionID string, messages []*aicorepb.Message, opts ChatOptions) (*aicorepb.ChatResponse, error) {
	return c.client.Chat(ctx, chatRequest(sessionID, messages, opts))
}

func (c *Client) ChatStream(ctx context.Context, sessionID string, messages []*aicorepb.Message, opts ChatOptions) (aicorepb.AIService_ChatStreamClient, error) {
	return c.client.ChatStream(ctx, chatRequest(sessionID, messages, opts))
}

func (c *Client) DeleteSessionData(ctx context.Context, sessionID string) (*aicorepb.DeleteSessionDataResponse, error) {
	return c.client.DeleteSessionData(ctx, &aicorepb.DeleteSessionDataRequest{SessionId: sessionID})
}

func (c *Client) DeleteDocuments(ctx context.Context, sessionID string, docIDs []string) (*aicorepb.DeleteDocumentsResponse, error) {
	return c.client.DeleteDocuments(ctx, &aicorepb.DeleteDocumentsRequest{SessionId: sessionID, DocIds: docIDs})
}

func (c *Client) ListDocuments(ctx context.Context, sessionID string) (*aicorepb.ListDocumentsResponse, error) {
	return c.client.ListDocuments(ctx, &aicorepb.ListDocumentsRequest{SessionId: sessionID})
}

// RunAgentStream starts an agent run in AI Core; cancelling ctx cancels it.
func (c *Client) RunAgentStream(ctx context.Context, req *aicorepb.RunAgentRequest) (aicorepb.AIService_RunAgentStreamClient, error) {
	return c.client.RunAgentStream(ctx, req)
}

func (c *Client) GetChatHistory(ctx context.Context, sessionID string) (*aicorepb.ChatHistoryResponse, error) {
	req := &aicorepb.ChatHistoryRequest{
		SessionId: sessionID,
	}
	return c.client.GetChatHistory(ctx, req)
}

func (c *Client) IngestDocuments(ctx context.Context, sessionID string, documents []*aicorepb.Document) (*aicorepb.IngestResponse, error) {
	req := &aicorepb.IngestRequest{
		SessionId: sessionID,
		Documents: documents,
	}
	return c.client.IngestDocuments(ctx, req)
}

func (c *Client) QueryRAG(ctx context.Context, sessionID, query string, k int32, filter map[string]string) (*aicorepb.QueryResponse, error) {
	req := &aicorepb.QueryRequest{
		SessionId: sessionID,
		Query:     query,
		K:         k,
		Filter:    filter,
	}
	return c.client.QueryRAG(ctx, req)
}

func (c *Client) Health(ctx context.Context) (*aicorepb.HealthResponse, error) {
	return c.client.Health(ctx, &aicorepb.HealthRequest{})
}

func (c *Client) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}
