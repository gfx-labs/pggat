//go:build !cgo

package hybrid

import (
	"gfx.cafe/gfx/pggat/lib/fed"
	"gfx.cafe/gfx/pggat/lib/fed/middlewares/eqp"
)

const classificationAvailable = false

func (*Pool) classifyPacket(fed.Packet, *eqp.Client) (fed.Packet, bool) {
	return nil, false
}
