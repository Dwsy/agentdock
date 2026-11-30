package observability

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/tiktoken-go/tokenizer"
	toolcore "github.com/uvwt/agentdock/internal/tool/core"
)

// TokenCountMode 控制工具与手动推理桥接的 token 估算口径：
// tiktoken（默认，使用 cl100k_base + 大文本采样外推）或 chars（纯 UTF-8 字符数 / 4 向上取整）。
type TokenCountMode string

const (
	TokenCountModeTiktoken TokenCountMode = "tiktoken"
	TokenCountModeChars    TokenCountMode = "chars"
)

// tokenSampleBytes 是 tiktoken BPE 统计的精确计数上限。
const tokenSampleBytes = 16 << 10

// largeJSONStringThreshold bounds when a top-level string field inside a result map
// is counted directly instead of escaped and marshaled through encoding/json.
const largeJSONStringThreshold = 2 * tokenSampleBytes

// tokenCodec 是共享的 cl100k_base 编码器，词表通过 sync.Once 懒加载。
var tokenCodec = sync.OnceValues(func() (tokenizer.Codec, error) {
	return tokenizer.Get(tokenizer.Cl100kBase)
})

var activeTokenCountMode atomic.Int32 // 0 = tiktoken (default), 1 = chars

// ParseTokenCountMode 解析并校验 token 估算模式；空字符串回落为 tiktoken。
func ParseTokenCountMode(value string) (TokenCountMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", string(TokenCountModeTiktoken):
		return TokenCountModeTiktoken, nil
	case string(TokenCountModeChars):
		return TokenCountModeChars, nil
	default:
		return "", fmt.Errorf("unsupported token count mode %q; expected tiktoken or chars", value)
	}
}

// SetTokenCountMode 切换全局默认 token 统计模式；未识别值回落为 tiktoken。
func SetTokenCountMode(mode TokenCountMode) {
	if mode == TokenCountModeChars {
		activeTokenCountMode.Store(1)
		return
	}
	activeTokenCountMode.Store(0)
}

// CurrentTokenCountMode 返回当前全局默认 token 统计模式。
func CurrentTokenCountMode() TokenCountMode {
	if activeTokenCountMode.Load() == 1 {
		return TokenCountModeChars
	}
	return TokenCountModeTiktoken
}

func normalizeTokenCountMode(mode TokenCountMode) TokenCountMode {
	if mode == TokenCountModeChars {
		return TokenCountModeChars
	}
	return TokenCountModeTiktoken
}

func tokensFromCharCount(chars int) int {
	if chars <= 0 {
		return 0
	}
	return (chars + 3) / 4
}

// CountTextTokens 按当前全局配置模式统计文本的 token 数。
func CountTextTokens(text string) int {
	return CountTextTokensWithMode(text, CurrentTokenCountMode())
}

// CountTextTokensWithMode 按指定模式统计文本的 token 数。
func CountTextTokensWithMode(text string, mode TokenCountMode) int {
	if text == "" {
		return 0
	}
	if normalizeTokenCountMode(mode) == TokenCountModeChars {
		return tokensFromCharCount(utf8.RuneCountInString(text))
	}
	sample := text
	if len(sample) > tokenSampleBytes {
		sample = sample[:tokenSampleBytes]
	}
	counted := countSampleTokens(sample)
	if len(sample) == len(text) {
		return counted
	}
	return counted * len(text) / len(sample)
}

// CountJSONTokens 按当前全局配置模式统计值经 JSON 序列化后的 token 数。
func CountJSONTokens(value any) int {
	return CountJSONTokensWithMode(value, CurrentTokenCountMode())
}

// CountJSONTokensWithMode 按指定模式统计值经 JSON 序列化后的 token 数。
func CountJSONTokensWithMode(value any, mode TokenCountMode) int {
	tokens, _ := measureJSON(value, normalizeTokenCountMode(mode), false)
	return tokens
}

// CountJSONUsage returns an estimated token count and the exact compact JSON
// encoding size. Both measurements are zero for an absent or unencodable value.
func CountJSONUsage(value any) (tokens int, size uint64) {
	return measureJSON(value, CurrentTokenCountMode(), true)
}

func measureJSON(value any, mode TokenCountMode, measureBytes bool) (tokens int, size uint64) {
	if value == nil {
		return 0, 0
	}
	switch v := value.(type) {
	case string:
		if len(v) > largeJSONStringThreshold {
			if measureBytes {
				size = uint64(2 + jsonStringContentBytes(v))
			}
			return CountTextTokensWithMode(v, mode), size
		}
	case []byte:
		if len(v) > largeJSONStringThreshold {
			size = uint64(base64.StdEncoding.EncodedLen(len(v)) + 2)
			if mode == TokenCountModeChars {
				return tokensFromCharCount(int(size)), size
			}
			return countLargeBytesTokens(v), size
		}
	case map[string]any:
		return measureJSONMap(v, mode, measureBytes)
	case toolcore.Result:
		return measureJSONMap(map[string]any(v), mode, measureBytes)
	}
	return measureEncodedJSON(value, mode, 0)
}

func countLargeBytesTokens(data []byte) int {
	encodedTotal := base64.StdEncoding.EncodedLen(len(data))
	const rawSampleMax = (tokenSampleBytes / 4) * 3
	raw := data
	if len(raw) > rawSampleMax {
		raw = raw[:rawSampleMax]
	}
	var sampleBuf [tokenSampleBytes]byte
	base64.StdEncoding.Encode(sampleBuf[:], raw)
	sampleLen := base64.StdEncoding.EncodedLen(len(raw))
	counted := countSampleTokens(string(sampleBuf[:sampleLen]))
	if sampleLen == encodedTotal {
		return counted
	}
	return counted * encodedTotal / sampleLen
}

func measureJSONMap(m map[string]any, mode TokenCountMode, measureBytes bool) (int, uint64) {
	var rest map[string]any
	largeChars, largeTokens := 0, 0
	var largeBytes uint64
	for k, entry := range m {
		if text, ok := entry.(string); ok && len(text) > largeJSONStringThreshold {
			if rest == nil {
				rest = make(map[string]any, len(m))
			}
			rest[k] = ""
			if measureBytes {
				largeBytes += uint64(jsonStringContentBytes(text))
			}
			if mode == TokenCountModeChars {
				largeChars += utf8.RuneCountInString(text)
			} else {
				largeTokens += CountTextTokensWithMode(text, mode)
			}
		}
	}
	if rest == nil {
		return measureEncodedJSON(m, mode, 0)
	}
	for k, entry := range m {
		if _, shortened := rest[k]; !shortened {
			rest[k] = entry
		}
	}
	tokens, size := measureEncodedJSON(rest, mode, largeChars)
	if size == 0 {
		return 0, 0
	}
	return tokens + largeTokens, size + largeBytes
}

// The standard library's v1 and v2 engines encode an invalid UTF-8 byte as
// either an escape or a literal replacement rune. Follow the installed encoder.
var jsonInvalidUTF8ExtraBytes = func() int {
	encoded, _ := json.Marshal("\xff")
	return len(encoded) - 3 // exclude the quotes and the original byte
}()

// Match encoding/json's default string escaping without allocating a second
// copy of multi-megabyte output strings. Quotes are counted by the caller.
func jsonStringContentBytes(text string) int {
	size := len(text)
	for i := 0; i < len(text); i++ {
		b := text[i]
		switch {
		case b >= utf8.RuneSelf:
			r, width := utf8.DecodeRuneInString(text[i:])
			switch {
			case r == utf8.RuneError && width == 1:
				size += jsonInvalidUTF8ExtraBytes
			case r == '\u2028' || r == '\u2029':
				size += 3
			}
			i += width - 1
		case b == '"' || b == '\\' || b == '\b' || b == '\f' || b == '\n' || b == '\r' || b == '\t':
			size++
		case b < 0x20 || b == '<' || b == '>' || b == '&':
			size += 5
		}
	}
	return size
}

type sampleCountWriter struct {
	buf       [tokenSampleBytes]byte
	sampleLen int
	total     int
}

func (w *sampleCountWriter) Write(p []byte) (int, error) {
	w.total += len(p)
	if remain := len(w.buf) - w.sampleLen; remain > 0 {
		n := copy(w.buf[w.sampleLen:], p[:min(len(p), remain)])
		w.sampleLen += n
	}
	return len(p), nil
}

type runeCountWriter struct {
	chars int
	total int
}

func (w *runeCountWriter) Write(p []byte) (int, error) {
	for _, b := range p {
		if b&0xc0 != 0x80 {
			w.chars++
		}
	}
	w.total += len(p)
	return len(p), nil
}

func measureEncodedJSON(value any, mode TokenCountMode, extraChars int) (tokens int, size uint64) {
	if mode == TokenCountModeChars {
		var w runeCountWriter
		if err := json.NewEncoder(&w).Encode(value); err != nil {
			return 0, 0
		}
		// The encoder appends one newline beyond the compact JSON value.
		return tokensFromCharCount(w.chars - 1 + extraChars), uint64(w.total - 1)
	}
	var w sampleCountWriter
	if err := json.NewEncoder(&w).Encode(value); err != nil {
		return 0, 0
	}
	total := w.total - 1
	sampleLen := min(w.sampleLen, total)
	counted := countSampleTokens(string(w.buf[:sampleLen]))
	return counted * total / sampleLen, uint64(total)
}

func countSampleTokens(sample string) int {
	codec, err := tokenCodec()
	if err != nil {
		return len(sample) / 4
	}
	counted, err := codec.Count(sample)
	if err != nil {
		return len(sample) / 4
	}
	return counted
}
