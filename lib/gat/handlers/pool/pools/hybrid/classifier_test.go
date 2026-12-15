//go:build cgo

package hybrid

import (
	"io"
	"testing"

	"gfx.cafe/gfx/pggat/lib/fed"
	"gfx.cafe/gfx/pggat/lib/fed/middlewares/eqp"
	packets "gfx.cafe/gfx/pggat/lib/fed/packets/v3.0"
)

func TestMalformedQueryReplaysWholePacketOnPrimary(t *testing.T) {
	ctx := t.Context()
	p := NewPool(ctx, Config{Classify: true})
	defer p.Close(ctx)
	m := NewMiddleware()
	query := packets.Query("SELECT 1\x00DELETE FROM t")
	packet, err := m.ReadPacket(ctx, &query)
	if err != nil {
		t.Fatal(err)
	}
	if _, replica := p.classifyPacket(packet, eqp.NewClient()); replica {
		t.Fatal("routed malformed Query by its read-only prefix")
	}
	m.Primary()
	replay, err := m.PreRead(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := io.ReadAll(replay.(fed.PendingPacket).Decoder)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != string(query)+"\x00" {
		t.Fatalf("primary got truncated Query: %q", payload)
	}
}

func TestMultiStatementQueryCannotAuthorizeParse(t *testing.T) {
	ctx := t.Context()
	p := NewPool(ctx, Config{Classify: true})
	defer p.Close(ctx)
	c := eqp.NewClient()
	query := packets.Query("SELECT 1; SELECT 2")
	if _, replica := p.classifyPacket(&query, c); !replica {
		t.Fatal("expected read-only simple query to use replica")
	}
	parse, err := c.ReadPacket(ctx, &packets.Parse{Query: string(query)})
	if err != nil {
		t.Fatal(err)
	}
	if _, replica := p.classifyPacket(parse, c); replica {
		t.Fatal("cached simple query allowed a multi-statement Parse on replica")
	}
}
