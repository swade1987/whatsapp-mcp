package backup

// mediaTypes maps WhatsApp's ZMESSAGETYPE to a media type name (measured against a real WhatsApp database).
var mediaTypes = map[int]string{
	0:  "link_preview",
	1:  "image",
	2:  "video",
	3:  "voice",
	7:  "link_preview",
	8:  "document",
	11: "gif",
	15: "sticker",
}

// MediaType names the kind of media a message carries: "" when it has no media file, "other" for
// a type with a file that is not in the map.
func MediaType(messageType int, mediaPath string) string {
	if mediaPath == "" {
		return ""
	}
	if t, ok := mediaTypes[messageType]; ok {
		return t
	}
	return "other"
}
