package protocol

import "strings"

// Short-style ACL. Short topics live in one shared tree (v1/…) that every
// short device sees, so the broker must not let a device publish downlink
// names into it or subscribe to other devices' uplinks. Downlinks themselves
// are delivered per device (PublishToUser), so subscribing to the downlink
// topics is all a device needs.

// shortPublishKinds are the uplink kinds a short device may publish. They are
// the same kinds ParseUplink accepts, so a publish the platform would not
// understand is refused at the broker.
var shortPublishKinds = map[string]bool{
	KindStatus:      true,
	KindTelemetry:   true,
	KindEvent:       true,
	KindAttrReport:  true,
	KindAttrRequest: true,
	KindRPCResponse: true,
	KindRPCRequest:  true,
	KindNTPRequest:  true,
	KindOTAVersion:  true,
	KindOTAQuery:    true,
	KindOTAProgress: true,
	KindLogs:        true,
}

// shortDownlinkRoots are the only short-tree topics a device may subscribe to
// (exact topics, or anything beneath them).
var shortDownlinkRoots = []string{
	ShortMe(ShortAttrResponse),
	ShortMe(ShortAttrUpdate),
	ShortMe(ShortRPCRequest),
	ShortMe(ShortRPCClientRes),
	ShortMe(ShortNTPResponse),
	ShortMe(ShortOTAUpdate),
	ShortMe(ShortOTACancel),
}

// ShortPublishAllowed reports whether a short device may publish to topic.
// Wildcards are never publishable. Downlink names (a/upd, r/req, o/upd, …)
// and unknown tails are refused.
func ShortPublishAllowed(topic string) bool {
	if !strings.HasPrefix(topic, PrefixShort) || strings.ContainsAny(topic, "+#") {
		return false
	}
	parts := strings.Split(topic, "/")
	if len(parts) < 2 {
		return false
	}
	return shortPublishKinds[NormalizeCapOp(strings.Join(parts[1:], "/"))]
}

// ShortSubscribeAllowed reports whether a short device may subscribe to filter.
// Only downlink roots are allowed; a filter must sit beneath one of them, so
// "v1/me/#", "v1/me/+" and uplink topics such as "v1/me/t" are refused.
func ShortSubscribeAllowed(filter string) bool {
	if strings.HasPrefix(filter, "$") {
		return false
	}
	for _, root := range shortDownlinkRoots {
		if topicWithin(filter, root) {
			return true
		}
	}
	return false
}

// topicWithin reports whether topic or filter equals root or lies beneath it.
// A trailing "/#" or "/+" on the filter is ignored for the root comparison.
func topicWithin(topic, root string) bool {
	root = strings.TrimSuffix(root, "/")
	if root == "" || topic == "#" || topic == "+" {
		return false
	}
	trimmed := strings.TrimSuffix(strings.TrimSuffix(topic, "/#"), "/+")
	if trimmed == root {
		return true
	}
	return strings.HasPrefix(topic, root+"/")
}
