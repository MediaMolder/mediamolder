// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MediaMolder/MediaMolder/twelvelabs"
)

// tlClientFromParams builds a *twelvelabs.Client from the standard auth
// params shared by every TwelveLabs processor.
//
// Params:
//   - api_key (string, optional): API key literal.
//   - api_key_env (string, default "TWELVELABS_API_KEY"): env var holding key.
//   - base_url (string, optional): override the API base URL (used by tests).
//   - log_file (string, optional): path to a JSONL file; every API round-trip
//     is appended as one JSON object per line.
//   - log_api_calls (bool, optional): if true, also log round-trips to stderr
//     via the standard logger in addition to (or instead of) log_file.
//
// Returns the resolved API key, a configured client, and an error if no key
// is available.
func tlClientFromParams(params map[string]any) (string, *twelvelabs.Client, error) {
	envName := "TWELVELABS_API_KEY"
	if s, ok := params["api_key_env"].(string); ok && s != "" {
		envName = s
	}
	key, _ := params["api_key"].(string)
	if key == "" {
		key = os.Getenv(envName)
	}
	if key == "" {
		// Fall back to the shared config-file resolver
		// (~/.config/mediamolder/twelvelabs.json).
		key, _ = twelvelabs.ResolveAPIKey("")
	}
	if key == "" {
		return "", nil, fmt.Errorf("twelvelabs: api key not set (env %q empty and no api_key param)", envName)
	}
	c := twelvelabs.New(key)
	if base, ok := params["base_url"].(string); ok && base != "" {
		c.BaseURL = base
	}

	// Install API call logger if requested.
	logFile, _ := params["log_file"].(string)
	logToStderr, _ := params["log_api_calls"].(bool)
	if logFile != "" || logToStderr {
		var loggers []func(twelvelabs.APILogEntry)
		if logFile != "" {
			fn, closer, err := newJSONLLogger(logFile)
			if err != nil {
				return "", nil, fmt.Errorf("twelvelabs: open log_file %q: %w", logFile, err)
			}
			_ = closer // file stays open for the process lifetime; OS closes on exit
			loggers = append(loggers, fn)
		}
		if logToStderr {
			loggers = append(loggers, func(e twelvelabs.APILogEntry) {
				log.Printf("twelvelabs api: %s %s status=%d dur=%dms err=%s",
					e.Method, e.URL, e.Status, e.DurationMS, e.Err)
			})
		}
		c = c.WithLogger(func(e twelvelabs.APILogEntry) {
			for _, fn := range loggers {
				fn(e)
			}
		})
	}
	return key, c, nil
}

// tlPollOpts pulls the optional poll_interval_s / poll_max_interval_s pair
// out of params, applying the same defaults as the TwelveLabs client itself
// (2s initial, 30s cap). 0 or unset is the default.
func tlPollOpts(params map[string]any) (twelvelabs.WaitOpts, error) {
	opts := twelvelabs.WaitOpts{InitialInterval: 2 * time.Second, MaxInterval: 30 * time.Second}
	initial, err := secondsParam(params, "poll_interval_s")
	if err != nil {
		return opts, err
	}
	maxI, err := secondsParam(params, "poll_max_interval_s")
	if err != nil {
		return opts, err
	}
	if initial > 0 {
		opts.InitialInterval = initial
	}
	if maxI > 0 {
		opts.MaxInterval = maxI
	}
	return opts, nil
}

// tlMaxConcurrent extracts the max_concurrent param, a whole number from 1
// to 64. 0 or unset is the default of 2.
func tlMaxConcurrent(params map[string]any) (int, error) {
	n, err := intParam(params, "max_concurrent")
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 2, nil
	}
	if n > 64 {
		return 0, fmt.Errorf("max_concurrent %d is above 64", n)
	}
	return n, nil
}

// tlStringList parses a []any (the JSON-decoded form of a string list) or a
// []string into a flat []string, dropping empty entries.
func tlStringList(v any) []string {
	switch xs := v.(type) {
	case []any:
		out := make([]string, 0, len(xs))
		for _, x := range xs {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(xs))
		for _, s := range xs {
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// tlUploadAndWait uploads a local file to the given index, waits for the
// resulting task to reach a terminal state, and returns the video_id.
// Used by twelvelabs_analyzer to obtain a video_id for Pegasus analyze.
func tlUploadAndWait(ctx context.Context, c *twelvelabs.Client, indexID, file string, opts twelvelabs.WaitOpts) (taskID, videoID string, err error) {
	task, err := c.CreateIndexTask(ctx, indexID, twelvelabs.TaskSource{File: file})
	if err != nil {
		return "", "", fmt.Errorf("create task: %w", err)
	}
	done, err := c.WaitForTask(ctx, task.ID, opts)
	if err != nil {
		return task.ID, "", fmt.Errorf("wait task %s: %w", task.ID, err)
	}
	return task.ID, done.VideoID, nil
}

// newJSONLLogger opens (or creates) path for appending and returns a logger
// function that marshals each APILogEntry as a single JSON line. The returned
// io.Closer should be called when the file is no longer needed; the caller is
// responsible for its lifecycle.
func newJSONLLogger(path string) (func(twelvelabs.APILogEntry), io.Closer, error) {
	logPath := filepath.Clean(path)
	if !filepath.IsAbs(logPath) {
		if cwd, err := os.Getwd(); err == nil {
			logPath = filepath.Join(cwd, logPath)
		}
	}
	if !strings.HasPrefix(logPath, string(filepath.Separator)) {
		return nil, nil, fmt.Errorf("log_file: invalid path %q", path)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	enc := json.NewEncoder(f)
	var mu sync.Mutex
	fn := func(e twelvelabs.APILogEntry) {
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(e)
	}
	return fn, f, nil
}
