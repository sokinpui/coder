package source

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sokinpui/coder/internal/project"
)

func SaveImageToRepo(data []byte, ext string) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("image data is empty")
	}

	normalizedExt := strings.TrimSpace(ext)
	if normalizedExt == "" {
		normalizedExt = ".png"
	} else if !strings.HasPrefix(normalizedExt, ".") {
		normalizedExt = "." + normalizedExt
	}

	repoRoot := project.Root()
	imagesDir := filepath.Join(repoRoot, ".coder", "images")
	if err := os.MkdirAll(imagesDir, 0755); err != nil {
		return "", fmt.Errorf("could not create images directory: %w", err)
	}

	filename := fmt.Sprintf("%d%s", time.Now().UnixNano(), normalizedExt)
	filePath := filepath.Join(imagesDir, filename)

	if err := os.WriteFile(filePath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to save image file: %w", err)
	}

	relPath, err := filepath.Rel(repoRoot, filePath)
	if err != nil {
		return filepath.ToSlash(filePath), nil
	}
	return filepath.ToSlash(relPath), nil
}
