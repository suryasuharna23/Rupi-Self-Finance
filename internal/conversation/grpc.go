package conversation

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"
	"unicode/utf8"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
	"github.com/suryasuharna23/rupi/internal/grpcx"
)

// maxTextLength is Telegram's own message limit.
const maxTextLength = 4096

// OutboundSource supplies the proactive messages for one channel.
type OutboundSource interface {
	Subscribe(ctx context.Context, channel string) (<-chan *conversationv1.OutboundMessage, error)
}

// Server exposes a Service as ConversationService.
type Server struct {
	conversationv1.UnimplementedConversationServiceServer
	svc      *Service
	outbound OutboundSource
}

func NewServer(svc *Service, outbound OutboundSource) *Server {
	return &Server{svc: svc, outbound: outbound}
}

func (s *Server) Register(srv *grpc.Server) { conversationv1.RegisterConversationServiceServer(srv, s) }

func (s *Server) HandleMessage(ctx context.Context, in *conversationv1.IncomingMessage) (*conversationv1.Reply, error) {
	switch {
	case in.GetChannel() == "" || in.GetMessageId() == "":
		return nil, grpcx.InvalidArgument("channel and message_id are required")
	case in.GetExternalUserId() <= 0:
		return nil, grpcx.InvalidArgument("external_user_id must be positive")
	case in.GetText() == "" && in.GetCallbackData() == "":
		return nil, grpcx.InvalidArgument("text or callback_data is required")
	case utf8.RuneCountInString(in.GetText()) > maxTextLength:
		return nil, grpcx.InvalidArgument("text is too long")
	}
	received := time.Now()
	if in.GetReceivedAt() != nil {
		received = in.GetReceivedAt().AsTime()
	}
	replies, err := s.svc.HandleMessage(ctx, Incoming{
		Channel: in.GetChannel(), MessageID: in.GetMessageId(), ChatID: in.GetChatId(),
		ExternalID: in.GetExternalUserId(), Text: in.GetText(), CallbackData: in.GetCallbackData(),
		ReceivedAt: received,
	})
	if err != nil {
		return nil, grpcx.Error(err)
	}
	out := &conversationv1.Reply{}
	for _, r := range replies {
		out.Messages = append(out.Messages, ReplyToProto(r))
	}
	return out, nil
}

func (s *Server) RedeemLinkCode(ctx context.Context, in *conversationv1.RedeemLinkCodeRequest) (*conversationv1.RedeemLinkCodeResponse, error) {
	if in.GetCode() == "" || len(in.GetCode()) > 32 {
		return nil, grpcx.InvalidArgument("code is required")
	}
	u, err := s.svc.RedeemLinkCode(ctx, in.GetCode())
	switch {
	case errors.Is(err, ErrLinkCodeInvalid):
		// One answer for malformed, unknown, used, and expired codes.
		return nil, status.Error(codes.NotFound, "the code is not valid or has expired")
	case err != nil:
		return nil, grpcx.Error(err)
	}
	return &conversationv1.RedeemLinkCodeResponse{
		UserId: u.ID, ExternalUserId: u.TelegramID, DisplayName: u.DisplayName, Timezone: u.Timezone,
	}, nil
}

func (s *Server) SubscribeOutbound(in *conversationv1.SubscribeRequest, stream grpc.ServerStreamingServer[conversationv1.OutboundMessage]) error {
	if in.GetChannel() == "" {
		return grpcx.InvalidArgument("channel is required")
	}
	ch, err := s.outbound.Subscribe(stream.Context(), in.GetChannel())
	if err != nil {
		return grpcx.Error(err)
	}
	for {
		select {
		case <-stream.Context().Done():
			return grpcx.Error(stream.Context().Err())
		case msg, ok := <-ch:
			if !ok {
				return grpcx.Error(stream.Context().Err())
			}
			if err := stream.Send(msg); err != nil {
				return err
			}
		}
	}
}

func ReplyToProto(r Reply) *conversationv1.ReplyMessage {
	out := &conversationv1.ReplyMessage{Text: r.Text}
	for _, row := range r.Buttons {
		pr := &conversationv1.ButtonRow{}
		for _, b := range row {
			pr.Buttons = append(pr.Buttons, &conversationv1.Button{Text: b.Text, Data: b.Data})
		}
		out.ButtonRows = append(out.ButtonRows, pr)
	}
	return out
}

func ReplyFromProto(m *conversationv1.ReplyMessage) Reply {
	r := Reply{Text: m.GetText()}
	for _, row := range m.GetButtonRows() {
		var buttons []Button
		for _, b := range row.GetButtons() {
			buttons = append(buttons, Button{Text: b.GetText(), Data: b.GetData()})
		}
		r.Buttons = append(r.Buttons, buttons)
	}
	return r
}

// ClientOptions returns the retry policy: none. HandleMessage ignores a
// repeated message id, so a retry after a lost response would answer nothing.
// Duplicate delivery is handled at the channel adapter.
func ClientOptions() grpcx.ClientOptions { return grpcx.ClientOptions{} }

// Client calls ConversationService for a channel adapter.
type Client struct {
	c conversationv1.ConversationServiceClient
}

func NewClient(c conversationv1.ConversationServiceClient) *Client { return &Client{c: c} }

func (c *Client) HandleMessage(ctx context.Context, in Incoming) ([]Reply, error) {
	out, err := c.c.HandleMessage(ctx, &conversationv1.IncomingMessage{
		Channel: in.Channel, MessageId: in.MessageID, ChatId: in.ChatID, ExternalUserId: in.ExternalID,
		Text: in.Text, CallbackData: in.CallbackData, ReceivedAt: timestamppb.New(in.ReceivedAt),
	})
	if err != nil {
		return nil, err
	}
	replies := make([]Reply, 0, len(out.GetMessages()))
	for _, m := range out.GetMessages() {
		replies = append(replies, ReplyFromProto(m))
	}
	return replies, nil
}

// Subscribe delivers proactive messages for a channel to deliver until ctx ends.
// It reconnects after a stream error, waiting between attempts.
func (c *Client) Subscribe(ctx context.Context, channel string, deliver func(chatID int64, r Reply)) {
	const retryDelay = 3 * time.Second
	for ctx.Err() == nil {
		stream, err := c.c.SubscribeOutbound(ctx, &conversationv1.SubscribeRequest{Channel: channel})
		if err == nil {
			for {
				msg, err := stream.Recv()
				if err != nil {
					if !errors.Is(err, io.EOF) && ctx.Err() == nil {
						slog.Warn("outbound stream ended", "err", err)
					}
					break
				}
				deliver(msg.GetChatId(), ReplyFromProto(msg.GetMessage()))
			}
		} else if ctx.Err() == nil {
			slog.Warn("subscribe to outbound messages failed", "err", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryDelay):
		}
	}
}

// RedeemedLink is the account a web login was linked to.
type RedeemedLink struct {
	UserID, DisplayName, Timezone string
	ExternalID                    int64
}

// RedeemLinkCode asks the Conversation Service which account a code belongs to.
// ErrLinkCodeInvalid means NOT_FOUND: wrong, used, or expired.
func (c *Client) RedeemLinkCode(ctx context.Context, code string) (RedeemedLink, error) {
	out, err := c.c.RedeemLinkCode(ctx, &conversationv1.RedeemLinkCodeRequest{Code: code})
	if status.Code(err) == codes.NotFound {
		return RedeemedLink{}, ErrLinkCodeInvalid
	}
	if err != nil {
		return RedeemedLink{}, err
	}
	return RedeemedLink{UserID: out.GetUserId(), ExternalID: out.GetExternalUserId(), DisplayName: out.GetDisplayName(), Timezone: out.GetTimezone()}, nil
}

// Direct lets the web app call a Service in the same process, as the single-
// process run does, where the gRPC client is not there.
type Direct struct{ Svc *Service }

func (d Direct) HandleMessage(ctx context.Context, in Incoming) ([]Reply, error) {
	return d.Svc.HandleMessage(ctx, in)
}

func (d Direct) RedeemLinkCode(ctx context.Context, code string) (RedeemedLink, error) {
	u, err := d.Svc.RedeemLinkCode(ctx, code)
	if err != nil {
		return RedeemedLink{}, err
	}
	return RedeemedLink{UserID: u.ID, ExternalID: u.TelegramID, DisplayName: u.DisplayName, Timezone: u.Timezone}, nil
}
