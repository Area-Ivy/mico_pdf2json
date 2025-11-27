package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	defaultListenAddr = ":3000"
	defaultGrobidURL  = "http://localhost:8080/api/processFulltextDocument"
	maxUploadSize     = 50 << 20 // 50 MiB
	requestTimeout    = 2 * time.Minute
)

func main() {
	gin.SetMode(gin.ReleaseMode)
	router := gin.Default()

	router.MaxMultipartMemory = maxUploadSize

	router.Static("/static", "./web")
	router.GET("/", func(c *gin.Context) {
		c.File("./web/index.html")
	})

	router.POST("/api/convert", convertHandler)

	addr := getEnv("LISTEN_ADDR", defaultListenAddr)
	log.Printf("Starting server on %s (GROBID: %s)", addr, grobidEndpoint())
	if err := router.Run(addr); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}

func convertHandler(c *gin.Context) {
	fileHeader, err := c.FormFile("file")
	if errors.Is(err, http.ErrMissingFile) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing file field \"file\""})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("read form file failed: %v", err)})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("unable to open uploaded file: %v", err)})
		return
	}
	defer file.Close()

	tei, err := forwardToGrobid(c.Request.Context(), fileHeader.Filename, file)
	if err != nil {
		var statusErr *httpError
		if errors.As(err, &statusErr) {
			c.JSON(statusErr.Status, gin.H{"error": statusErr.Message})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}

	result := gin.H{
		"filename": fileHeader.Filename,
		"tei":      tei,
	}

	if tree, err := teiToJSON(tei); err == nil {
		result["tei_json"] = tree
	} else {
		log.Printf("TEI to JSON conversion failed: %v", err)
	}

	c.JSON(http.StatusOK, result)
}

func forwardToGrobid(ctx context.Context, filename string, file io.Reader) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("input", filename)
	if err != nil {
		return "", fmt.Errorf("create form file failed: %w", err)
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", fmt.Errorf("copy file data failed: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("close multipart writer failed: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, grobidEndpoint(), body)
	if err != nil {
		return "", fmt.Errorf("build GROBID request failed: %w", err)
	}
	req.Header.Set("Accept", "application/xml")
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("call GROBID failed: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read GROBID response failed: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &httpError{Status: resp.StatusCode, Message: fmt.Sprintf("GROBID returned status %d: %s", resp.StatusCode, string(data))}
	}

	return string(data), nil
}

func grobidEndpoint() string {
	return getEnv("GROBID_URL", defaultGrobidURL)
}

type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string {
	return e.Message
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type teiJSONNode struct {
	Tag      string            `json:"tag"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Text     string            `json:"text,omitempty"`
	Children []teiJSONNode     `json:"children,omitempty"`
}

func teiToJSON(tei string) (*teiJSONNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(tei))
	for {
		tok, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("parse TEI failed: %w", err)
		}
		switch start := tok.(type) {
		case xml.StartElement:
			node, err := parseElement(decoder, start)
			if err != nil {
				return nil, err
			}
			return &node, nil
		default:
			continue
		}
	}
}

func parseElement(decoder *xml.Decoder, start xml.StartElement) (teiJSONNode, error) {
	node := teiJSONNode{
		Tag:   start.Name.Local,
		Attrs: map[string]string{},
	}
	for _, attr := range start.Attr {
		node.Attrs[attr.Name.Local] = attr.Value
	}
	if len(node.Attrs) == 0 {
		node.Attrs = nil
	}

	for {
		tok, err := decoder.Token()
		if err != nil {
			return node, err
		}

		switch t := tok.(type) {
		case xml.StartElement:
			child, err := parseElement(decoder, t)
			if err != nil {
				return node, err
			}
			node.Children = append(node.Children, child)
		case xml.CharData:
			text := strings.TrimSpace(string(t))
			if text != "" {
				if node.Text != "" {
					node.Text += " "
				}
				node.Text += text
			}
		case xml.EndElement:
			if t.Name == start.Name {
				if len(node.Children) == 0 {
					node.Children = nil
				}
				return node, nil
			}
		}
	}
}
