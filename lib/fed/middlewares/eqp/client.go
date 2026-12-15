package eqp

import (
	"context"
	"gfx.cafe/gfx/pggat/lib/fed"
)

type Client struct {
	state State
}

func NewClient() *Client {
	return new(Client)
}

func (T *Client) PreRead(ctx context.Context, _ bool) (fed.Packet, error) {
	return nil, nil
}

func (T *Client) ReadPacket(ctx context.Context, packet fed.Packet) (fed.Packet, error) {
	return T.state.C2S(packet)
}

func (T *Client) WritePacket(ctx context.Context, packet fed.Packet) (fed.Packet, error) {
	return T.state.S2C(packet)
}

func (T *Client) PostWrite(ctx context.Context) (fed.Packet, error) {
	return nil, nil
}

func (T *Client) Set(ctx context.Context, other *Client) {
	T.state.Set(&other.state)
}

// PendingQuery returns the SQL of a single Parse or Bind read at an idle boundary.
// A Bind can only use a statement confirmed by ParseComplete.
func (T *Client) PendingQuery() (string, bool) {
	s := &T.state
	if s.pendingCloses.Length() != 0 || s.pendingPreparedStatements.Length()+s.pendingPortals.Length() != 1 {
		return "", false
	}
	if s.pendingPreparedStatements.Length() == 1 {
		return s.pendingPreparedStatements.Get(0).parse.Query, true
	}
	statement, ok := s.preparedStatements[s.pendingPortals.Get(0).Source]
	if !ok {
		return "", false
	}
	return statement.Query, true
}

var _ fed.Middleware = (*Client)(nil)
