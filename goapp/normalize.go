package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		v, ok := m[key]
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			if strings.TrimSpace(x) != "" {
				return strings.TrimSpace(x)
			}
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		case json.Number:
			return x.String()
		}
	}
	return ""
}

func firstNumber(m map[string]any, keys ...string) float64 {
	for _, key := range keys {
		if v, ok := m[key].(float64); ok {
			return v
		}
	}
	return 0
}

func firstBool(m map[string]any, keys ...string) (bool, bool) {
	for _, key := range keys {
		if v, ok := m[key].(bool); ok {
			return v, true
		}
	}
	return false, false
}

func textFromNode(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if s := textFromNode(item); strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		for _, key := range []string{"text", "message", "content", "last_agent_message"} {
			if s, ok := x[key].(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
		for _, key := range []string{"content", "parts"} {
			if arr, ok := x[key].([]any); ok {
				if s := textFromNode(arr); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	return ""
}

func toReadablePath(p, distro string) string {
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") && distro != "" {
		return `\\wsl.localhost\` + distro + strings.ReplaceAll(p, "/", `\`)
	}
	return p
}

func projectName(cwd, distro string, aliases map[string]string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return "unknown"
	}
	dir := toReadablePath(cwd, distro)
	for i := 0; i < 16; i++ {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			name := filepath.Base(dir)
			if alias := aliases[name]; alias != "" {
				return alias
			}
			return name
		}
		parent := filepath.Dir(dir)
		if parent == dir || parent == "." {
			break
		}
		dir = parent
	}
	name := filepath.Base(strings.TrimRight(cwd, `/\`))
	if alias := aliases[name]; alias != "" {
		return alias
	}
	if name == "" || name == "." {
		return "unknown"
	}
	return name
}

func isQuestion(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasSuffix(text, "?") || strings.HasSuffix(text, "？")
}

// Use lifecycle metadata, never words in the assistant's reply: a successful
// task may itself be about implementing cancellation.
func isInterrupted(eventName string, payload map[string]any) bool {
	normalize := func(s string) string {
		return strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(s))
	}
	isCancellation := func(s string) bool {
		switch normalize(s) {
		case "interrupt", "interrupted", "abort", "aborted", "cancel", "canceled", "cancelled",
			"userinterrupt", "userinterrupted", "usercanceled", "usercancelled", "useraborted",
			"turnaborted", "turninterrupted", "turncanceled", "turncancelled",
			"taskaborted", "taskinterrupted", "taskcanceled", "taskcancelled":
			return true
		}
		return false
	}
	if isCancellation(eventName) {
		return true
	}
	for _, key := range []string{"terminationReason", "termination_reason", "stop_reason", "stopReason", "finish_reason", "finishReason", "reason", "status", "state", "hook_event_name", "event_name", "eventName", "event", "type"} {
		if isCancellation(firstString(payload, key)) {
			return true
		}
	}
	for _, key := range []string{"interrupted", "aborted", "canceled", "cancelled"} {
		if value, _ := firstBool(payload, key); value {
			return true
		}
	}
	if turn, ok := payload["turn"].(map[string]any); ok {
		return isInterrupted("", turn)
	}
	return false
}

// Legacy Codex notify omits transcript_path and cancellation metadata. Resolve
// the rollout by thread ID so an interrupted turn cannot reuse an older reply.
func codexTranscriptPath(sessionID, distro string) string {
	if _, err := uuid.Parse(sessionID); err != nil {
		return ""
	}
	root := os.Getenv("CODEX_HOME")
	if distro != "" && runtime.GOOS == "windows" {
		home := wslHome(distro)
		if home == "" {
			return ""
		}
		root = toReadablePath(strings.TrimRight(home, "/")+"/.codex", distro)
	} else if root == "" {
		root = homePath(".codex")
	}
	matches, _ := filepath.Glob(filepath.Join(root, "sessions", "*", "*", "*", "rollout-*-"+sessionID+".jsonl"))
	if len(matches) == 1 {
		return matches[0]
	}
	return ""
}

func classifyKind(eventName string, payload map[string]any) string {
	name := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(eventName))
	switch name {
	case "preinvocation", "userpromptsubmit", "userpromptsubmitted", "beforeagent", "beforeagentstart", "agentstart", "turnstart", "sessionbusy", "running":
		return "turn_start"
	case "turnendsilent", "agentend":
		return "turn_end_silent"
	}
	if firstString(payload, "terminationReason") == "ERROR" {
		return "error"
	}
	if s := firstString(payload, "error"); s != "" {
		return "error"
	}
	if strings.Contains(name, "subagent") {
		return "subagent_end"
	}
	if strings.Contains(name, "error") || strings.Contains(name, "failed") || strings.Contains(name, "failure") {
		return "error"
	}
	if strings.Contains(name, "permission") || strings.Contains(name, "notification") || strings.Contains(name, "blocked") || strings.Contains(name, "waiting") {
		return "blocked"
	}
	if strings.Contains(name, "sessionstart") {
		return "session_start"
	}
	if strings.Contains(name, "sessionend") || strings.Contains(name, "sessionshutdown") {
		return "session_end"
	}
	return "turn_end"
}

func readTail(path string, maxBytes int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil
	}
	start := stat.Size() - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, 0); err != nil {
		return nil
	}
	buf := make([]byte, stat.Size()-start)
	n, _ := f.Read(buf)
	return buf[:n]
}

func parseTimeValue(v any) int64 {
	switch x := v.(type) {
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
			return t.UnixMilli()
		}
	case float64:
		if x < 1e12 {
			return int64(x * 1000)
		}
		return int64(x)
	}
	return 0
}

func assistantText(object map[string]any) string {
	payload := object
	if p, ok := object["payload"].(map[string]any); ok {
		payload = p
	}
	typ := firstString(payload, "type")
	if typ == "" {
		typ = firstString(object, "type")
	}
	role := firstString(object, "role")
	if role == "" {
		if msg, ok := object["message"].(map[string]any); ok {
			role = firstString(msg, "role")
		}
	}
	if role == "" {
		role = firstString(payload, "role")
	}
	if typ == "task_complete" {
		return firstString(payload, "last_agent_message")
	}
	if typ == "agent_message" {
		return firstString(payload, "message")
	}
	if role == "assistant" || typ == "assistant" {
		if msg, ok := object["message"]; ok {
			if s := textFromNode(msg); s != "" {
				return s
			}
		}
		return textFromNode(payload)
	}
	if role == "model" || typ == "gemini" {
		return textFromNode(object)
	}
	return ""
}

func readTranscript(path, distro, turnID string) (message, excerpt string, start int64, skip string) {
	path = toReadablePath(path, distro)
	data := readTail(path, 2*1024*1024)
	if len(data) == 0 {
		return "", "", 0, ""
	}
	lines := strings.Split(string(data), "\n")
	var excerptParts []string
	lifecycleChecked := false
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var object map[string]any
		if json.Unmarshal([]byte(line), &object) != nil {
			continue
		}
		if message == "" {
			message = strings.TrimSpace(assistantText(object))
		}
		payload := object
		if p, ok := object["payload"].(map[string]any); ok {
			payload = p
		}
		typ := firstString(payload, "type")
		if !lifecycleChecked && (typ == "task_started" || typ == "task_complete" || typ == "turn_aborted") {
			if turnID == "" || firstString(payload, "turn_id", "turnId", "turn-id") == turnID {
				lifecycleChecked = true
				if isInterrupted(typ, payload) {
					return "", "", 0, "user-canceled"
				}
			}
		}
		role := firstString(object, "role")
		if typ == "task_started" {
			if t := parseTimeValue(object["timestamp"]); t > 0 && start == 0 {
				start = t
			}
		}
		if typ == "USER_INPUT" || (firstString(object, "source") == "USER_EXPLICIT") {
			if t := parseTimeValue(object["created_at"]); t > 0 {
				start = t
			}
		}
		if role == "user" && start == 0 {
			start = parseTimeValue(object["timestamp"])
		}
	}
	for i := len(lines) - 1; i >= 0 && len(excerptParts) < 40; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var object map[string]any
		if json.Unmarshal([]byte(line), &object) != nil {
			continue
		}
		payload := object
		if p, ok := object["payload"].(map[string]any); ok {
			payload = p
		}
		if s := strings.TrimSpace(textFromNode(payload)); s != "" {
			excerptParts = append([]string{truncate(s, 800)}, excerptParts...)
		}
	}
	return message, truncate(strings.Join(excerptParts, "\n"), 5000), start, ""
}

func readTranscriptUser(path, distro string) string {
	if path == "" {
		return ""
	}
	data := readTail(toReadablePath(path, distro), 512*1024)
	if len(data) == 0 {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var object map[string]any
		if json.Unmarshal([]byte(line), &object) != nil {
			continue
		}
		payload := object
		if p, ok := object["payload"].(map[string]any); ok {
			payload = p
		}
		if firstString(payload, "type") == "user_message" {
			if text := firstString(payload, "message"); text != "" {
				return truncate(text, 1000)
			}
		}
		if firstString(object, "source") == "USER_EXPLICIT" && firstString(object, "type") == "USER_INPUT" {
			if text := textFromNode(object); text != "" {
				return truncate(text, 1000)
			}
		}
		role := firstString(object, "role")
		message, _ := object["message"].(map[string]any)
		if role == "" && message != nil {
			role = firstString(message, "role")
		}
		if role != "user" {
			continue
		}
		if message != nil {
			if content, ok := message["content"].([]any); ok {
				hasText := false
				for _, part := range content {
					if partMap, ok := part.(map[string]any); ok && firstString(partMap, "type") == "text" {
						hasText = true
						break
					}
				}
				if !hasText {
					continue
				}
			}
			if text := textFromNode(message); text != "" {
				return truncate(text, 1000)
			}
		}
		if text := textFromNode(payload); text != "" {
			return truncate(text, 1000)
		}
	}
	return ""
}

var (
	agyTruncatedRE   = regexp.MustCompile(`(?i)\n?<truncated \d+ bytes>\n?`)
	agyUserRequestRE = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
)

func unwrapAgyUserRequest(s string) string {
	if m := agyUserRequestRE.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return strings.TrimSpace(s)
}

func hasTruncatedField(object map[string]any, field string) bool {
	arr, ok := object["truncated_fields"].([]any)
	if !ok {
		return false
	}
	for _, item := range arr {
		if s, ok := item.(string); ok && s == field {
			return true
		}
	}
	return false
}

func readAgyFullStepContent(transcriptPath, stepIndex string) string {
	if stepIndex == "" || filepath.Base(transcriptPath) != "transcript.jsonl" {
		return ""
	}
	fullPath := filepath.Join(filepath.Dir(transcriptPath), "transcript_full.jsonl")
	data := readTail(fullPath, 2*1024*1024)
	if len(data) == 0 {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var object map[string]any
		if json.Unmarshal([]byte(line), &object) != nil {
			continue
		}
		if firstString(object, "step_index") == stepIndex &&
			firstString(object, "source") == "MODEL" &&
			firstString(object, "type") == "PLANNER_RESPONSE" {
			return strings.TrimSpace(firstString(object, "content"))
		}
	}
	return ""
}

func readAgyTranscript(path, distro string) (message, excerpt, userMessage string, start int64, stepID string) {
	if strings.TrimSpace(path) == "" {
		return "", "", "", 0, ""
	}
	readable := toReadablePath(path, distro)
	data := readTail(readable, 2*1024*1024)
	if len(data) == 0 {
		return "", "", "", 0, ""
	}
	lines := strings.Split(string(data), "\n")
	var excerptParts []string
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var object map[string]any
		if json.Unmarshal([]byte(line), &object) != nil {
			continue
		}
		if stepID == "" {
			stepID = firstString(object, "step_index")
		}
		src := firstString(object, "source")
		typ := firstString(object, "type")
		if src == "USER_EXPLICIT" || typ == "USER_INPUT" {
			if start == 0 {
				if t := parseTimeValue(object["created_at"]); t > 0 {
					start = t
				}
			}
			if userMessage == "" && typ == "USER_INPUT" {
				if u := unwrapAgyUserRequest(firstString(object, "content")); u != "" {
					userMessage = truncate(u, 1000)
				}
			}
			break
		}
		if src == "MODEL" && typ == "PLANNER_RESPONSE" {
			content := strings.TrimSpace(firstString(object, "content"))
			if content != "" {
				if hasTruncatedField(object, "content") {
					if full := readAgyFullStepContent(readable, firstString(object, "step_index")); full != "" {
						content = full
					}
				}
				content = strings.TrimSpace(agyTruncatedRE.ReplaceAllString(content, "\n"))
				if message == "" {
					message = content
				}
			}
			continue
		}
		if typ != "GENERIC" && len(excerptParts) < 20 {
			if s := strings.TrimSpace(firstString(object, "content")); s != "" {
				excerptParts = append([]string{truncate(s, 800)}, excerptParts...)
			}
		}
	}
	return message, truncate(strings.Join(excerptParts, "\n"), 5000), userMessage, start, stepID
}

func isCodexMetadataMessage(text string) bool {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, "```") && strings.HasSuffix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = strings.TrimSpace(strings.TrimSuffix(s[idx+1:], "```"))
		}
	}
	if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
		return false
	}
	var obj map[string]any
	if json.Unmarshal([]byte(s), &obj) != nil || len(obj) == 0 || len(obj) > 4 {
		return false
	}
	hasValue := false
	for k, v := range obj {
		switch k {
		case "title", "description", "thread_name", "summary":
		default:
			return false
		}
		str, ok := v.(string)
		if !ok {
			return false
		}
		if strings.TrimSpace(str) != "" {
			hasValue = true
		}
	}
	return hasValue
}

func resolveCodexSession(sessionID string) (rolloutPath string, persisted bool, hasStore bool) {
	codexDir := homePath(".codex")
	sessionsDir := filepath.Join(codexDir, "sessions")
	archivedDir := filepath.Join(codexDir, "archived_sessions")
	indexPath := filepath.Join(codexDir, "session_index.jsonl")

	if info, err := os.Stat(sessionsDir); err == nil && info.IsDir() {
		hasStore = true
		var match string
		_ = filepath.WalkDir(sessionsDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasSuffix(d.Name(), ".jsonl") && strings.Contains(d.Name(), sessionID) {
				match = p
				return fs.SkipAll
			}
			return nil
		})
		if match != "" {
			return match, true, true
		}
	}
	if info, err := os.Stat(archivedDir); err == nil && info.IsDir() {
		hasStore = true
		if entries, err := os.ReadDir(archivedDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") && strings.Contains(e.Name(), sessionID) {
					return filepath.Join(archivedDir, e.Name()), true, true
				}
			}
		}
	}
	if info, err := os.Stat(indexPath); err == nil && !info.IsDir() {
		hasStore = true
		if tail := readTail(indexPath, 512*1024); bytes.Contains(tail, []byte(sessionID)) {
			return "", true, true
		}
	}
	return "", false, hasStore
}

func truncate(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func Normalize(agent string, root map[string]any, distro, cwd, eventOverride string) (Event, string) {
	if isInterrupted(eventOverride, root) {
		return Event{}, "user-canceled"
	}
	payload := root
	if p, ok := root["payload"].(map[string]any); ok {
		if _, hasSession := root["session_id"]; !hasSession {
			if _, hasCwd := root["cwd"]; !hasCwd {
				payload = p
			}
		}
	}
	if active, ok := firstBool(payload, "stop_hook_active"); ok && active {
		return Event{}, "stop_hook_active"
	}
	if idle, ok := firstBool(payload, "fullyIdle"); ok && !idle {
		return Event{}, "background-tasks-running"
	}
	if isInterrupted(eventOverride, payload) {
		return Event{}, "user-canceled"
	}

	eventName := eventOverride
	if eventName == "" {
		eventName = firstString(payload, "hook_event_name", "event_name", "eventName", "event", "type")
	}
	kind := classifyKind(eventName, payload)
	sessionID := firstString(payload, "session_id", "sessionId", "session-id", "thread_id", "threadId", "thread-id", "conversation_id", "conversationId", "conversation-id")
	turnID := firstString(payload, "turn_id", "turnId", "turn-id", "message_id", "messageId", "response_id", "responseId", "request_id", "generation_id")
	if agent != "agy" && turnID == "" {
		turnID = firstString(payload, "executionNum")
	}
	cwdValue := firstString(payload, "cwd", "workspace", "workspace_path", "working_directory", "project_path", "projectPath", "root")
	if cwdValue == "" {
		if paths, ok := payload["workspacePaths"].([]any); ok && len(paths) > 0 {
			cwdValue, _ = paths[0].(string)
		}
	}
	if cwdValue == "" {
		cwdValue = cwd
	}
	transcript := firstString(payload, "transcript_path", "transcriptPath", "transcript-path", "session-file", "transcript")

	// Fast-path non-speaking lifecycle events without scanning transcripts.
	if kind == "turn_start" || kind == "turn_end_silent" || kind == "session_end" {
		return Event{
			TS:         time.Now().UnixMilli(),
			Agent:      agent,
			Distro:     distro,
			Project:    projectName(cwdValue, distro, loadConfig().ProjectAliases),
			Kind:       kind,
			SessionID:  sessionID,
			TurnID:     turnID,
			Cwd:        cwdValue,
			Transcript: transcript,
		}, ""
	}

	rawMessage := ""
	for _, key := range []string{"last_assistant_message", "lastAssistantMessage", "last-assistant-message", "last_message", "lastMessage", "last-message", "assistant_message", "prompt_response", "response", "message", "text", "output"} {
		if v, ok := payload[key]; ok {
			if s := textFromNode(v); strings.TrimSpace(s) != "" {
				rawMessage = strings.TrimSpace(s)
				break
			}
		}
	}
	if transcript == "" && agent == "codex" {
		transcript = codexTranscriptPath(sessionID, distro)
	}
	if agent == "codex" {
		if eph, ok := firstBool(payload, "ephemeral", "is_ephemeral", "isEphemeral"); ok && eph {
			return Event{}, "codex-ephemeral"
		}
		if isCodexMetadataMessage(rawMessage) {
			return Event{}, "codex-thread-metadata"
		}
		if transcript == "" && sessionID != "" && distro == "" {
			rollout, persisted, hasStore := resolveCodexSession(sessionID)
			if hasStore && !persisted {
				return Event{}, "codex-ephemeral"
			}
			if rollout != "" {
				transcript = rollout
			}
		}
	}
	var (
		message     string
		excerpt     string
		start       int64
		skip        string
		userMessage string
	)
	if agent == "agy" {
		var agyUser, agyStepID string
		message, excerpt, agyUser, start, agyStepID = readAgyTranscript(transcript, distro)
		if turnID == "" && agyStepID != "" {
			if execNum := firstString(payload, "executionNum"); execNum != "" {
				turnID = "step:" + agyStepID + ":" + execNum
			} else {
				turnID = "step:" + agyStepID
			}
		}
		userMessage = unwrapAgyUserRequest(firstString(payload, "lastUserInput", "last_user_input", "prompt", "user_message"))
		if userMessage == "" {
			userMessage = agyUser
		}
	} else {
		message, excerpt, start, skip = readTranscript(transcript, distro, turnID)
		if skip != "" {
			return Event{}, skip
		}
		userMessage = firstString(payload, "lastUserInput", "last_user_input", "prompt", "user_message")
		if userMessage == "" {
			if messages, ok := payload["input-messages"].([]any); ok && len(messages) > 0 {
				userMessage = textFromNode(messages[len(messages)-1])
			}
		}
		if userMessage == "" {
			userMessage = readTranscriptUser(transcript, distro)
		}
	}
	if rawMessage != "" {
		message = rawMessage
	}
	if agent == "codex" && isCodexMetadataMessage(message) {
		return Event{}, "codex-thread-metadata"
	}
	if message != "" {
		excerpt = ""
	}
	if agent == "unknown" && sessionID == "" && strings.TrimSpace(message) == "" {
		return Event{}, "no-content"
	}

	state := "completed"
	if kind == "error" {
		state = "error"
	} else if agent == "agy" {
		state = "completed"
	} else if isQuestion(message) {
		state = "blocked"
	}

	duration := int64(0)
	if start > 0 {
		duration = time.Now().UnixMilli() - start
		if duration < 0 {
			duration = 0
		}
	}

	return Event{
		TS:          time.Now().UnixMilli(),
		Agent:       agent,
		Distro:      distro,
		Project:     projectName(cwdValue, distro, loadConfig().ProjectAliases),
		Kind:        kind,
		State:       state,
		SessionID:   sessionID,
		TurnID:      turnID,
		Message:     message,
		UserMessage: truncate(userMessage, 1000),
		Excerpt:     excerpt,
		Cwd:         cwdValue,
		Transcript:  transcript,
		DurationMs:  duration,
	}, ""
}
