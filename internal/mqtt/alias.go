package mqtt

import (
	"fmt"
	"math"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"
)

// topicAliasLimit clamps the configured ceiling to the range MQTT 5 allows.
// A small number is deliberate: every alias a client registers costs a topic
// string held for the lifetime of its connection.
func topicAliasLimit(n int) uint16 {
	if n <= 0 {
		return 0
	}
	if n > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(n)
}

// OnPacketRead resolves inbound topic aliases. mochi applies its alias map
// after OnACLCheck, so a PUBLISH that carries only an alias would reach the
// ACL as an empty topic and be denied. Resolving here hands the whole
// pipeline — ACL, ingest, rules — the real topic name.
func (h *platHook) OnPacketRead(cl *mochi.Client, pk packets.Packet) (packets.Packet, error) {
	// An alias beyond the ceiling is the library's to refuse; registering it
	// here would let a client grow the table with values it can never use.
	if h.b.aliasMax == 0 || cl.Net.Inline ||
		pk.FixedHeader.Type != packets.Publish || !pk.Properties.TopicAliasFlag ||
		pk.Properties.TopicAlias == 0 || pk.Properties.TopicAlias > h.b.aliasMax {
		return pk, nil
	}
	// Set registers the pair when a topic name came along (3.3.2.3.4) and
	// returns the stored one when the name was left out.
	topic := cl.State.TopicAliases.Inbound.Set(pk.Properties.TopicAlias, pk.TopicName)
	if topic == "" {
		h.b.note("warn", "alias_unregistered", cl.ID, string(cl.Properties.Username), cl.Net.Remote,
			"", fmt.Sprintf("topic alias %d was never registered", pk.Properties.TopicAlias), 0)
		return pk, packets.ErrProtocolViolation // [MQTT-3.3.2-7]
	}
	pk.TopicName = topic
	pk.Properties.TopicAliasFlag = false
	pk.Properties.TopicAlias = 0
	return pk, nil
}

// OnPacketEncode patches two gaps in the embedded server: it announces the
// topic alias ceiling in CONNACK, which mochi never sends, and it aliases the
// publishes the platform writes straight to a session (PublishToUser,
// PublishToDevice) instead of routing them through the server.
func (h *platHook) OnPacketEncode(cl *mochi.Client, pk packets.Packet) packets.Packet {
	if h.b.aliasMax == 0 || cl.Net.Inline || pk.ProtocolVersion != 5 {
		return pk
	}
	switch pk.FixedHeader.Type {
	case packets.Connack:
		// Without this property a compliant client must not send aliases at all
		// [MQTT-3.2.2-19], however capable the server is.
		if pk.ReasonCode == packets.CodeSuccess.Code {
			pk.Properties.TopicAliasMaximum = h.b.aliasMax
		}
	case packets.Publish:
		if pk.Properties.TopicAliasFlag || pk.TopicName == "" || cl.Properties.Props.TopicAliasMaximum == 0 {
			return pk
		}
		alias, registered := cl.State.TopicAliases.Outbound.Set(pk.TopicName)
		if alias == 0 {
			return pk // client declined aliases, or its table is full
		}
		pk.Properties.TopicAliasFlag = true
		pk.Properties.TopicAlias = alias
		if registered {
			pk.TopicName = "" // the alias already carries this topic
		}
	}
	return pk
}
