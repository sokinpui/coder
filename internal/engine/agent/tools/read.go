package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

const maxReadTextBytes = 2 * 1024 * 1024

type ReadFileTool struct{}

var _ TargetExtractorTool = (*ReadFileTool)(nil)

func (t *ReadFileTool) Declaration() ToolDeclaration {
	return ToolDeclaration{
		Type:        "function",
		Name:        "read",
		Description: "Read the content of a file from the filesystem. Supports text and code files (returns plain text), images (.png, .jpg, .jpeg, .webp, etc., loaded into visual context), and PDF documents (attached as native document or rendered into visual context).",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{
					"type":        "string",
					"description": "The relative or absolute path of the file to read",
				},
				"pages": map[string]any{
					"type":        "string",
					"description": "Optional comma-separated page numbers or ranges to render when reading a PDF in image mode (e.g. '1-3', '1,5'). Ignored in native PDF mode and for other files.",
				},
			},
			"required": []string{"path"},
		},
	}
}

func (t *ReadFileTool) ExtractTarget(arguments string) string {
	return extractJSONField(arguments, "path")
}

func (t *ReadFileTool) Execute(ctx context.Context, arguments string) (string, error) {
	out, _, err := t.ExecuteWithImages(ctx, arguments)
	return out, err
}

func (t *ReadFileTool) ExecuteWithImages(ctx context.Context, arguments string) (string, []types.Message, error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}

	var params struct {
		Path  string `json:"path"`
		Pages string `json:"pages"`
	}

	if err := json.Unmarshal([]byte(arguments), &params); err != nil || params.Path == "" {
		trimmed := strings.TrimSpace(arguments)
		if !strings.HasPrefix(trimmed, "{") && trimmed != "" {
			params.Path = trimmed
		} else if err != nil {
			return "", nil, fmt.Errorf("invalid arguments: %w", err)
		}
	}

	if strings.TrimSpace(params.Path) == "" {
		return "", nil, fmt.Errorf("path is required")
	}
	params.Path = source.ExpandHome(params.Path)

	ext := strings.ToLower(filepath.Ext(params.Path))
	if ext == ".pdf" {
		return t.readPDF(ctx, params.Path, params.Pages)
	}

	if isImageExt(ext) {
		return t.readImage(ctx, params.Path)
	}

	return t.readText(ctx, params.Path)
}

func (t *ReadFileTool) readPDF(ctx context.Context, path, pages string) (string, []types.Message, error) {
	if pdf.ModeFromContext(ctx) == pdf.ModeImage {
		sessID := pdf.SessionIDFromContext(ctx)
		msg, err := pdf.RenderPDF(sessID, path, pages)
		if err != nil {
			return "", nil, fmt.Errorf("failed to render PDF %s: %w", path, err)
		}

		FileTrackerFromContext(ctx).MarkRead(path)
		meta, _ := types.ParsePDFMetadata(msg.Content)
		return fmt.Sprintf("Successfully rendered PDF %s (%d page(s))", path, meta.PageCount), []types.Message{msg}, nil
	}

	msg, err := pdf.LoadNativePDF(path)
	if err != nil {
		return "", nil, fmt.Errorf("failed to read PDF %s: %w", path, err)
	}

	FileTrackerFromContext(ctx).MarkRead(path)
	meta, _ := types.ParsePDFMetadata(msg.Content)
	return fmt.Sprintf("Successfully attached PDF %s (%d bytes)", path, meta.Size), []types.Message{msg}, nil
}

func (t *ReadFileTool) readImage(ctx context.Context, path string) (string, []types.Message, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}

	if len(data) == 0 {
		return "", nil, fmt.Errorf("image file %s is empty", path)
	}

	FileTrackerFromContext(ctx).MarkRead(path)

	imgMsg := types.Message{
		ID:      types.NewMessageID(),
		Type:    types.ImageMessage,
		Content: storeImagePath(path),
		Data:    data,
	}

	return fmt.Sprintf("Successfully read image %s (%d bytes)", path, len(data)), []types.Message{imgMsg}, nil
}

func storeImagePath(path string) string {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	absPath = filepath.Clean(absPath)
	if repoRoot := project.Root(); repoRoot != "" {
		if rel, err := filepath.Rel(repoRoot, absPath); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(absPath)
}

func (t *ReadFileTool) readText(ctx context.Context, path string) (string, []types.Message, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", nil, err
	}
	if info.Size() > maxReadTextBytes {
		return "", nil, fmt.Errorf("cannot read %s: file size (%d bytes) exceeds %d byte limit", path, info.Size(), maxReadTextBytes)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}

	if bytes.Contains(data, []byte{0}) || !utf8.Valid(data) {
		return "", nil, fmt.Errorf("cannot read %s: not a valid plain text file", path)
	}

	FileTrackerFromContext(ctx).MarkRead(path)
	if len(data) == 0 {
		return "(empty file)", nil, nil
	}

	return string(data), nil, nil
}

func isImageExt(ext string) bool {
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		return true
	default:
		return false
	}
}

func init() {
	DefaultRegistry.Register(&ReadFileTool{})
}
