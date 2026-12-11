package provider

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nemuio-o/createcode/internal/model"
)

// Content part types used by Message.Parts. "text" and "image_url" match the
// OpenAI wire format; "image_base64" is an in-process convenience that clients
// convert to their native representation.
const (
	PartText        = "text"
	PartImageURL    = "image_url"
	PartImageBase64 = "image_base64"
)

// MaxImageBytes bounds a single decoded image.
const MaxImageBytes = 10 << 20

// allowedImageTypes is the image MIME allowlist (png/jpeg/webp/gif).
var allowedImageTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
	"image/gif":  true,
}

// ImageURLPart is the OpenAI-compatible image_url payload.
type ImageURLPart struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

// ContentPart is one element of a multimodal message. Existing text-only
// callers keep using Message.Content; Parts is an additive representation.
type ContentPart struct {
	Type      string        `json:"type"`
	Text      string        `json:"text,omitempty"`
	ImageURL  *ImageURLPart `json:"image_url,omitempty"`
	MediaType string        `json:"media_type,omitempty"`
	Data      string        `json:"data,omitempty"`
}

// TextPart returns a text content part.
func TextPart(text string) ContentPart {
	return ContentPart{Type: PartText, Text: text}
}

// ImageURLPartOf returns an image_url content part.
func ImageURLPartOf(url, detail string) ContentPart {
	return ContentPart{Type: PartImageURL, ImageURL: &ImageURLPart{URL: url, Detail: detail}}
}

// Base64ImagePart returns a base64 image content part.
func Base64ImagePart(mediaType, data string) ContentPart {
	return ContentPart{Type: PartImageBase64, MediaType: mediaType, Data: data}
}

// HasImages reports whether the message carries any image part.
func (m Message) HasImages() bool {
	for _, p := range m.Parts {
		if p.Type == PartImageURL || p.Type == PartImageBase64 {
			return true
		}
	}
	return false
}

// AllowedImageType reports whether mediaType is in the image allowlist.
func AllowedImageType(mediaType string) bool {
	return allowedImageTypes[strings.ToLower(strings.TrimSpace(mediaType))]
}

// ValidateImageParts rejects unsupported MIME types, malformed base64 and
// oversized images.
func ValidateImageParts(parts []ContentPart) error {
	for _, p := range parts {
		switch p.Type {
		case PartText:
			continue
		case PartImageURL:
			if p.ImageURL == nil || strings.TrimSpace(p.ImageURL.URL) == "" {
				return fmt.Errorf("image_url part is missing a URL")
			}
			if mediaType, data, ok := ParseDataURL(p.ImageURL.URL); ok {
				if err := validateBase64Image(mediaType, data); err != nil {
					return err
				}
			} else if !isHTTPURL(p.ImageURL.URL) {
				return fmt.Errorf("image_url must be an http(s) URL or a data URL")
			}
		case PartImageBase64:
			if err := validateBase64Image(p.MediaType, p.Data); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported content part %q", p.Type)
		}
	}
	return nil
}

func validateBase64Image(mediaType, data string) error {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if !allowedImageTypes[mediaType] {
		return fmt.Errorf("unsupported image type %q (want png, jpeg, webp or gif)", mediaType)
	}
	if strings.TrimSpace(data) == "" {
		return fmt.Errorf("image data is empty")
	}
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return fmt.Errorf("image data is not valid base64")
	}
	if len(decoded) > MaxImageBytes {
		return fmt.Errorf("image is too large: %d bytes (max %d)", len(decoded), MaxImageBytes)
	}
	return nil
}

// ParseDataURL splits a base64 data URL into its media type and payload.
func ParseDataURL(raw string) (mediaType, data string, ok bool) {
	if !strings.HasPrefix(raw, "data:") {
		return "", "", false
	}
	rest := strings.TrimPrefix(raw, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return "", "", false
	}
	meta := rest[:comma]
	if !strings.HasSuffix(meta, ";base64") {
		return "", "", false
	}
	return strings.TrimSuffix(meta, ";base64"), rest[comma+1:], true
}

func isHTTPURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// OpenAIContentParts renders parts as the OpenAI content array.
func OpenAIContentParts(parts []ContentPart) ([]map[string]any, error) {
	if err := ValidateImageParts(parts); err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case PartText:
			out = append(out, map[string]any{"type": "text", "text": p.Text})
		case PartImageURL:
			image := map[string]any{"url": p.ImageURL.URL}
			if p.ImageURL.Detail != "" {
				image["detail"] = p.ImageURL.Detail
			}
			out = append(out, map[string]any{"type": "image_url", "image_url": image})
		case PartImageBase64:
			url := "data:" + p.MediaType + ";base64," + p.Data
			out = append(out, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		}
	}
	return out, nil
}

// SupportsImageModel reports whether the catalog marks the model as vision.
func SupportsImageModel(nameOrID string) bool { return model.SupportsVision(nameOrID) }

// validateOutgoingParts validates parts and rejects images for non-vision models.
func validateOutgoingParts(modelName string, messages []Message) error {
	for _, m := range messages {
		if len(m.Parts) == 0 {
			continue
		}
		if err := ValidateImageParts(m.Parts); err != nil {
			return err
		}
		if m.HasImages() && !SupportsImageModel(modelName) {
			return fmt.Errorf("model %q does not support image input", modelName)
		}
	}
	return nil
}

// MarshalJSON keeps the legacy string content and emits an OpenAI content array
// when Parts are present.
func (m Message) MarshalJSON() ([]byte, error) {
	content := any(m.Content)
	if len(m.Parts) > 0 && m.Role != RoleTool && m.Role != RoleSystem && m.Role != "developer" {
		parts, err := OpenAIContentParts(m.Parts)
		if err != nil {
			return nil, err
		}
		content = parts
	}
	type wire struct {
		Role       Role       `json:"role"`
		Content    any        `json:"content"`
		ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
		ToolCallID string     `json:"tool_call_id,omitempty"`
		Name       string     `json:"name,omitempty"`
	}
	return json.Marshal(wire{
		Role:       m.Role,
		Content:    content,
		ToolCalls:  m.ToolCalls,
		ToolCallID: m.ToolCallID,
		Name:       m.Name,
	})
}

// UnmarshalJSON accepts both string content and OpenAI content arrays so a
// provider response is readable without losing the text.
func (m *Message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Role       Role            `json:"role"`
		Content    json.RawMessage `json:"content"`
		ToolCalls  []ToolCall      `json:"tool_calls"`
		ToolCallID string          `json:"tool_call_id"`
		Name       string          `json:"name"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Role = raw.Role
	m.ToolCalls = raw.ToolCalls
	m.ToolCallID = raw.ToolCallID
	m.Name = raw.Name
	m.Content = ""
	m.Parts = nil
	content := strings.TrimSpace(string(raw.Content))
	if content == "" || content == "null" {
		return nil
	}
	if content[0] == '"' {
		return json.Unmarshal(raw.Content, &m.Content)
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL    string `json:"url"`
			Detail string `json:"detail"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(raw.Content, &parts); err != nil {
		return err
	}
	var text strings.Builder
	for _, p := range parts {
		switch p.Type {
		case "text":
			text.WriteString(p.Text)
			m.Parts = append(m.Parts, TextPart(p.Text))
		case "image_url":
			text.WriteString("[image]")
			m.Parts = append(m.Parts, ImageURLPartOf(p.ImageURL.URL, p.ImageURL.Detail))
		}
	}
	m.Content = text.String()
	return nil
}
