//go:build cgo

package hybrid

import (
	"strings"
	"unicode/utf8"

	"github.com/DataDog/pg-proxy/pkg/classifier"

	"gfx.cafe/gfx/pggat/lib/fed"
	"gfx.cafe/gfx/pggat/lib/fed/middlewares/eqp"
	packets "gfx.cafe/gfx/pggat/lib/fed/packets/v3.0"
)

const classificationAvailable = true

// classifyPacket returns the first packet for the replica. The primary path
// always replays the original bytes from Middleware, even on a decoding error.
func (T *Pool) classifyPacket(packet fed.Packet, client *eqp.Client) (fed.Packet, bool) {
	switch packet.Type() {
	case packets.TypeQuery:
		var query packets.Query
		if err := fed.ToConcrete(&query, packet); err != nil || query.Length() != packet.Length() {
			return nil, false
		}
		// ToConcrete consumed the pending packet; forward the decoded query instead.
		return &query, T.classifySQL(string(query)).ReadOnly
	case packets.TypeParse, packets.TypeBind:
		sql, ok := client.PendingQuery()
		if !ok {
			return nil, false
		}
		result := T.classifySQL(sql)
		// Unlike a simple Query, a Parse cannot contain multiple statements.
		return packet, result.ReadOnly && result.StatementCount == 1
	default:
		return nil, false
	}
}

func (T *Pool) classifySQL(sql string) classifier.Classification {
	const maxKeyBytes = 4096
	cacheable := len(sql) <= maxKeyBytes
	if cacheable {
		if result, ok := T.classifications.Get(sql); ok {
			return result.(classifier.Classification)
		}
	}
	if !utf8.ValidString(sql) || strings.IndexByte(sql, 0) >= 0 {
		return classifier.Classification{}
	}
	result, err := classifier.Classify(sql)
	if err != nil {
		return classifier.Classification{}
	}
	if cacheable {
		T.classifications.Add(strings.Clone(sql), result)
	}
	return result
}
