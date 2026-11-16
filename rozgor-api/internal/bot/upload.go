package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	tgbot "github.com/go-telegram/bot"
)

// defaultAPIServer is the Telegram Bot API.
const defaultAPIServer = "https://api.telegram.org"

// errRender marks an error of the document's own rendering (as opposed to
// the upload): the export failed, so nothing was sent.
type errRender struct{ err error }

func (e *errRender) Error() string { return "render document: " + e.err.Error() }
func (e *errRender) Unwrap() error { return e.err }

// errUploadEnded is how the upload side stops the writer (the request failed
// or the server answered); a write failing with it is not a render error.
var errUploadEnded = errors.New("bot: upload ended")

// renderFailure returns the writer's own error, if it failed by itself. A
// write that failed because the upload ended (errUploadEnded) or because the
// HTTP transport closed the request body (io.ErrClosedPipe: a timeout, a
// network error) is not one: the request's own error is the cause.
func renderFailure(werr error) error {
	var re *errRender
	if errors.As(werr, &re) && !errors.Is(re, errUploadEnded) && !errors.Is(re, io.ErrClosedPipe) {
		return re
	}
	return nil
}

// sendDocument uploads d to chatID with sendDocument, streaming: the
// multipart body is written through a pipe while d.Write renders the file
// (page by page from the database), so the file is never held in memory.
// The go-telegram library builds every request body in memory first, which
// is why this one request is made here. A rendering error aborts the
// upload (Telegram then receives a truncated body and sends nothing) and is
// returned as an *errRender. Telegram's errors are returned in the
// library's form (tgbot.ErrorForbidden, tgbot.ErrorBadRequest,
// *tgbot.MigrateError, …) so deliveryError and chatOutcome classify them.
func (b *Bot) sendDocument(ctx context.Context, chatID int64, d *document) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	writeDone := make(chan error, 1)
	go func() {
		err := func() error {
			fields := [][2]string{{"chat_id", strconv.FormatInt(chatID, 10)}}
			if d.Caption != "" {
				fields = append(fields, [2]string{"caption", capCaption(d.Caption)}, [2]string{"parse_mode", "HTML"})
			}
			for _, f := range fields {
				if err := mw.WriteField(f[0], f[1]); err != nil {
					return err
				}
			}
			part, err := mw.CreateFormFile("document", d.Name)
			if err != nil {
				return err
			}
			if err := d.Write(ctx, part); err != nil {
				return &errRender{err}
			}
			return mw.Close()
		}()
		pw.CloseWithError(err) // nil: the body ends here
		writeDone <- err
	}()

	base := b.cfg.APIServerURL
	if base == "" {
		base = defaultAPIServer
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/bot"+b.cfg.Token+"/sendDocument", pr)
	if err != nil {
		pr.CloseWithError(errUploadEnded)
		<-writeDone
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		pr.CloseWithError(errUploadEnded)
		if rerr := renderFailure(<-writeDone); rerr != nil {
			return rerr
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			ue.URL = strings.ReplaceAll(ue.URL, b.cfg.Token, "***")
		}
		return fmt.Errorf("error do request for method sendDocument, %w", err)
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	// The server answered: stop (or finish) writing either way.
	pr.CloseWithError(errUploadEnded)
	if err := renderFailure(<-writeDone); err != nil {
		return err
	}
	if rerr != nil {
		return fmt.Errorf("error read response body for method sendDocument, %w", rerr)
	}
	return telegramResult("sendDocument", resp.StatusCode, body)
}

// errEntityTooLarge marks Telegram's 413: the uploaded file is too large.
var errEntityTooLarge = errors.New("request entity too large")

// telegramResult decodes a Bot API answer into nil or an error of the
// go-telegram library's kinds.
func telegramResult(method string, status int, body []byte) error {
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		ErrorCode   int    `json:"error_code"`
		Parameters  struct {
			RetryAfter      int `json:"retry_after"`
			MigrateToChatID int `json:"migrate_to_chat_id"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return fmt.Errorf("error decode response body for method %s, status %d: %w", method, status, err)
	}
	if r.OK {
		return nil
	}
	switch r.ErrorCode {
	case http.StatusForbidden:
		return fmt.Errorf("%w, %s", tgbot.ErrorForbidden, r.Description)
	case http.StatusRequestEntityTooLarge:
		// Still a bad request for the callers that classify by that; the
		// backup tells it apart (errEntityTooLarge).
		return fmt.Errorf("%w, %w, %s", tgbot.ErrorBadRequest, errEntityTooLarge, r.Description)
	case http.StatusBadRequest:
		if r.Parameters.MigrateToChatID != 0 {
			return &tgbot.MigrateError{Message: fmt.Sprintf("%s: %s", tgbot.ErrorBadRequest, r.Description), MigrateToChatID: r.Parameters.MigrateToChatID}
		}
		return fmt.Errorf("%w, %s", tgbot.ErrorBadRequest, r.Description)
	case http.StatusTooManyRequests:
		return &tgbot.TooManyRequestsError{Message: fmt.Sprintf("%s, %s", tgbot.ErrorTooManyRequests, r.Description), RetryAfter: r.Parameters.RetryAfter}
	}
	return fmt.Errorf("error response from telegram for method %s, %d %s", method, r.ErrorCode, r.Description)
}

// capCaption keeps a caption within Telegram's limit (whole lines).
func capCaption(s string) string {
	if utf16Len(s) <= maxCaptionUnits {
		return s
	}
	lines := strings.Split(s, "\n")
	for len(lines) > 1 && utf16Len(strings.Join(lines, "\n")) > maxCaptionUnits {
		lines = lines[:len(lines)-1]
	}
	out := strings.Join(lines, "\n")
	if utf16Len(out) > maxCaptionUnits {
		return string([]rune(out)[:maxCaptionUnits/2])
	}
	return out
}
