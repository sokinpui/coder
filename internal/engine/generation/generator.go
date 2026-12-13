package generation

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/types"
)

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIFile struct {
	Filename string `json:"filename,omitempty"`
	FileData string `json:"file_data,omitempty"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
	File     *openAIFile     `json:"file,omitempty"`
}

type responseContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
	Filename string          `json:"filename,omitempty"`
	FileData string          `json:"file_data,omitempty"`
}

type responseNonStreamResponse struct {
	Output []struct {
		Type    string `json:"type"`
		Role    string `json:"role"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

const (
	initialStreamBufferSize = 64 * 1024
	maxStreamBufferSize     = 10 * 1024 * 1024
)

type Generator struct {
	Config     config.ModelConfig
	TitleModel string
	BaseURL    string
	Protocol   string
	APIKey     string
}

func New(cfg *config.Config) (*Generator, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	protocol := cfg.Server.Protocol
	if protocol == "" {
		protocol = "chat"
	}
	return &Generator{
		Config:     cfg.Coder.ModelConfig(),
		TitleModel: cfg.Title.ModelCode,
		BaseURL:    cfg.Server.URL,
		Protocol:   protocol,
		APIKey:     cfg.Server.APIKey,
	}, nil
}

func (g *Generator) getChatURL() string {
	return strings.TrimSuffix(g.BaseURL, "/") + "/chat/completions"
}

func (g *Generator) getResponsesURL() string {
	return strings.TrimSuffix(g.BaseURL, "/") + "/responses"
}

func (g *Generator) GenerateTask(ctx context.Context, systemInstruction string, messages []types.ChatMessage, tools []types.ToolDeclaration, streamChan chan<- types.StreamChunk, generationConfig *config.ModelConfig) {
	defer close(streamChan)

	genConfig := g.Config
	if generationConfig != nil {
		genConfig = *generationConfig
	}
	if strings.EqualFold(g.Protocol, "responses") {
		g.generateResponsesTask(ctx, systemInstruction, messages, tools, streamChan, &genConfig)
		return
	}
	g.generateChatTask(ctx, systemInstruction, messages, tools, streamChan, &genConfig)
}

func (g *Generator) doStreamingPost(ctx context.Context, url string, jsonBody []byte) (*http.Response, error) {
	httpReq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	if g.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+g.APIKey)
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, context.Canceled
		}
		return nil, fmt.Errorf("failed to connect to server: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		errMsg, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("server returned %d: %s", resp.StatusCode, string(errMsg))
	}

	return resp, nil
}

func isPDFChatMessage(msg types.ChatMessage) bool {
	return msg.MimeType == "application/pdf" || bytes.HasPrefix(msg.Data, []byte("%PDF-"))
}

func detectImageMimeType(data []byte) string {
	if len(data) == 0 {
		return "image/png"
	}
	mimeType := http.DetectContentType(data)
	if strings.HasPrefix(mimeType, "image/") {
		return mimeType
	}
	return "image/png"
}
