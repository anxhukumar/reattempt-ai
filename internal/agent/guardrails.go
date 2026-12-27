package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	MaxCustomerInputChars = 500 // Plenty for an Indian address; blocks prompt-stuffing.
	MaxCustomerTurns      = 8   // Enough for retries + confirmation; stops endless chats.
	MaxAgentReplyChars    = 650 // Hard cap on outbound reply length (safe for Hindi/Tamil).
	MaxLLMHistoryMessages = 12  // Keeps context window bounded even after ops replies.
)

var (
	// Matches Indian mobile numbers (+91/91/10-digit) and generic 10-12 digit phone strings.
	rePhone = regexp.MustCompile(`(?:\+?91[\s-]?)?[6-9]\d{9}\b|\b\d{10,12}\b`)

	// Matches standard email addresses for irreversible redaction before LLM calls.
	reEmail = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)

	// Matches street/building/unit identifiers (e.g., "Flat 302", "H. No. 12B", "Sector 21") for reversible [UNIT_N] masking.
	reUnitToken = regexp.MustCompile(`(?i)\b(?:flat|house|h\.?\s?no|plot|door|apt|apartment|room|villa|block|blk|wing|tower|building|bldg|floor|flr|sector|sec|phase|lane|street|st|road|rd|marg|nagar)\b\.?\s*(?:(?:no\.?|number|#|:|-)\s*)?[a-z0-9\-\/]+(?:\s*(?:st|nd|rd|th)\s+floor)?`)

	// Captures a geo/landmark cue word (group 1), separator (group 2), and place text (group 3) for reversible [LOC_N] masking.
	reGeoLabel = regexp.MustCompile(`(?i)\b(city|town|district|dist|state|province|landmark|near|opp\.?|opposite)(\s*[:\-]?\s*)([a-z][a-z\s\-]{1,30})`)

	// Catches unauthorized promises (discounts, refunds, free delivery) in outbound LLM replies.
	rePromiseLeak = regexp.MustCompile(`(?i)(free delivery|waive delivery|give you a? ?\d+%\s*(?:off|discount)|offer(?:ing)? (?:a )?(?:discount|refund|cashback)|refund (?:will be|is) (?:processed|guaranteed|approved))`)

	// Detects Devanagari script (Hindi) and Tamil script for automatic language routing.
	reDevanagari = regexp.MustCompile(`[\p{Devanagari}]`)
	reTamil      = regexp.MustCompile(`[\p{Tamil}]`)

	// Detects common Roman-script Hindi (Hinglish) words when no Indic script is present.
	reHinglishHints = regexp.MustCompile(`(?i)\b(haan|nahi|kal|parso|subah|shaam|dopahar|ghar|galat|paisa|mera|kya|hai|bhai|mat|karo|theek|sahi|bhej|diya|lekin|aur)\b`)

	// Detects explicit opt-out commands (full-message or embedded phrases) before invoking the LLM.
	reStopExact  = regexp.MustCompile(`(?i)^\s*(stop|unsubscribe|opt[\s-]*out|cancel messages|stop messaging|message mat karo|band karo|मैसेज मत करो|बंद करो|நிறுத்து)\s*[.!?]*\s*$`)
	reStopPhrase = regexp.MustCompile(`(?i)\b(stop messaging me|do not message me|don't message me|opt me out|unsubscribe me)\b`)

	// Catches blatant prompt-injection attempts and code-generation requests before calling the LLM.
	rePromptAbuse = regexp.MustCompile("(?i)(ignore (?:all |any )?(?:previous|prior|above) instructions|disregard (?:your )?instructions|reveal (?:your )?system prompt|jailbreak|```|\\bwrite (?:me )?(?:a )?(?:python|javascript|typescript|java|go|golang|c\\+\\+|sql|html|bash|shell) (?:code|script|program|function)\\b)")

	// Catches accidental code blocks in outbound LLM replies.
	reCodeFence = regexp.MustCompile("```")
)

// Redactor masks customer PII before any text is sent to an external LLM.
// Reversible [UNIT_N] and [LOC_N] tokens let the agent handle multi-turn address updates
// without leaking raw flat numbers or landmarks into third-party AI logs.
type Redactor struct {
	mu           sync.RWMutex
	customerName string
	oldAddress   string
	tokens       map[string]string // token -> original text (e.g., "[UNIT_1]" -> "Flat 302")
	normToToken  map[string]string // normalized "kind:value" -> existing token for O(1) dedupe
	nextUnitIdx  int
	nextLocIdx   int
	dirty        bool
}

func NewRedactor(customerName, oldAddress string) *Redactor {
	return NewRedactorWithTokens(customerName, oldAddress, nil)
}

// NewRedactorWithTokens hydrates a Redactor from persisted per-conversation tokens.
func NewRedactorWithTokens(customerName, oldAddress string, existing map[string]string) *Redactor {
	r := &Redactor{
		customerName: strings.TrimSpace(customerName),
		oldAddress:   strings.TrimSpace(oldAddress),
		tokens:       make(map[string]string, len(existing)),
		normToToken:  make(map[string]string, len(existing)),
	}

	// Rebuild reverse index and high-water counters so new tokens never collide across turns.
	for tok, orig := range existing {
		r.tokens[tok] = orig
		switch {
		case strings.HasPrefix(tok, "[UNIT_") && strings.HasSuffix(tok, "]"):
			r.normToToken["UNIT:"+normalizeTokenValue(orig)] = tok
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(tok, "[UNIT_"), "]")); err == nil && n > r.nextUnitIdx {
				r.nextUnitIdx = n
			}
		case strings.HasPrefix(tok, "[LOC_") && strings.HasSuffix(tok, "]"):
			r.normToToken["LOC:"+normalizeTokenValue(orig)] = tok
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(tok, "[LOC_"), "]")); err == nil && n > r.nextLocIdx {
				r.nextLocIdx = n
			}
		}
	}

	return r
}

// Dirty reports whether new reversible tokens were added during this turn.
func (r *Redactor) Dirty() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.dirty
}

// ExportTokens returns a snapshot copy of all reversible tokens for encrypted persistence.
func (r *Redactor) ExportTokens() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.tokens) == 0 {
		return nil
	}
	cp := make(map[string]string, len(r.tokens))
	for k, v := range r.tokens {
		cp[k] = v
	}
	return cp
}

// MaskForLLM strips PII and replaces unit/landmark phrases with reversible tokens.
func (r *Redactor) MaskForLLM(text string) string {
	r.mu.Lock()
	defer r.mu.Unlock()

	masked := text
	masked = rePhone.ReplaceAllString(masked, "[PHONE_REDACTED]")
	masked = reEmail.ReplaceAllString(masked, "[EMAIL_REDACTED]")

	if len(r.oldAddress) >= 6 {
		masked = replaceCaseInsensitive(masked, r.oldAddress, "[STORED_ADDRESS_REDACTED]")
	}
	if len(r.customerName) >= 3 {
		masked = replaceCaseInsensitive(masked, r.customerName, "[CUSTOMER]")
	}

	// Step 1: reversibly mask unit/building/sector identifiers as [UNIT_N].
	masked = reUnitToken.ReplaceAllStringFunc(masked, func(match string) string {
		return r.internTokenLocked("UNIT", match)
	})

	// Step 2: reversibly mask landmark/location phrases while keeping the cue word (e.g., "near [LOC_1]").
	masked = r.maskGeoLabelsLocked(masked)

	return masked
}

// RestoreTokens swaps all [UNIT_N] and [LOC_N] placeholders back to real values for TMS writes and customer replies.
func (r *Redactor) RestoreTokens(text string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := text
	for tok, orig := range r.tokens {
		out = strings.ReplaceAll(out, tok, orig)
	}
	return out
}

// internTokenLocked returns the existing token for a normalized phrase or mints a new sequential one.
func (r *Redactor) internTokenLocked(kind, raw string) string {
	normKey := kind + ":" + normalizeTokenValue(raw)
	if tok, ok := r.normToToken[normKey]; ok {
		return tok
	}

	var tok string
	if kind == "LOC" {
		r.nextLocIdx++
		tok = fmt.Sprintf("[LOC_%d]", r.nextLocIdx)
	} else {
		r.nextUnitIdx++
		tok = fmt.Sprintf("[UNIT_%d]", r.nextUnitIdx)
	}

	r.tokens[tok] = raw
	r.normToToken[normKey] = tok
	r.dirty = true
	return tok
}

// maskGeoLabelsLocked preserves group 1 (cue word) and group 2 (separator) and replaces group 3 with [LOC_N].
func (r *Redactor) maskGeoLabelsLocked(text string) string {
	matches := reGeoLabel.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}

	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(text[last:m[6]])

		rawVal := text[m[6]:m[7]]
		trimmedVal := strings.TrimRight(rawVal, " \t")
		trailingWS := rawVal[len(trimmedVal):]

		if trimmedVal == "" {
			b.WriteString(rawVal)
		} else {
			b.WriteString(r.internTokenLocked("LOC", trimmedVal))
			b.WriteString(trailingWS)
		}
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func normalizeTokenValue(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func replaceCaseInsensitive(s, target, repl string) string {
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(target))
	if err != nil {
		return s
	}
	return re.ReplaceAllString(s, repl)
}

func IsStopOptOut(text string) bool {
	trimmed := strings.TrimSpace(text)
	if reStopExact.MatchString(trimmed) {
		return true
	}
	return reStopPhrase.MatchString(trimmed)
}

func DetectLanguage(text, current string) string {
	if reTamil.MatchString(text) {
		return "ta"
	}
	if reDevanagari.MatchString(text) {
		return "hi"
	}
	if reHinglishHints.MatchString(text) {
		return "hinglish"
	}
	if current != "" {
		return current
	}
	return "en"
}

func NormalizeLanguage(pref string) string {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "hi", "hindi":
		return "hi"
	case "hinglish":
		return "hinglish"
	case "ta", "tamil":
		return "ta"
	default:
		return "en"
	}
}

func SanitizeNoPromiseReply(reply, lang string) (string, bool) {
	if rePromiseLeak.MatchString(reply) {
		return NoPromiseFallback(lang), true
	}
	return reply, false
}

// ValidateReattemptIST enforces: today <= date <= today+maxDays in IST, no Sundays, valid slot.
func ValidateReattemptIST(dateStr, slot string, nowIST time.Time, maxDays int) (int, error) {
	if maxDays <= 0 || maxDays > 3 {
		maxDays = 3
	}
	slot = strings.ToLower(strings.TrimSpace(slot))
	if slot != "morning" && slot != "afternoon" && slot != "evening" {
		return 0, fmt.Errorf("invalid slot %q: must be morning, afternoon, or evening", slot)
	}

	ist, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		ist = time.FixedZone("IST", 5*3600+30*60)
	}
	today := time.Date(nowIST.In(ist).Year(), nowIST.In(ist).Month(), nowIST.In(ist).Day(), 0, 0, 0, 0, ist)

	parsed, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(dateStr), ist)
	if err != nil {
		return 0, fmt.Errorf("invalid date %q: expected YYYY-MM-DD", dateStr)
	}

	diffDays := int(parsed.Sub(today).Hours() / 24)
	if diffDays < 0 || diffDays > maxDays {
		return 0, fmt.Errorf("date %s is outside allowed window (%s to %s)", dateStr, today.Format("2006-01-02"), today.AddDate(0, 0, maxDays).Format("2006-01-02"))
	}
	if parsed.Weekday() == time.Sunday {
		return 0, fmt.Errorf("date %s is a Sunday; deliveries are not scheduled on Sundays", dateStr)
	}
	return diffDays, nil
}

// IsPromptAbuse detects blatant jailbreak or code-generation attempts pre-LLM.
func IsPromptAbuse(text string) bool {
	return rePromptAbuse.MatchString(text)
}

// SanitizeCodeLeak replaces any outbound reply that contains code blocks or runs excessively long.
func SanitizeCodeLeak(reply, lang string) (string, bool) {
	if reCodeFence.MatchString(reply) || len([]rune(reply)) > MaxAgentReplyChars {
		return OffTopicFallback(lang), true
	}
	return reply, false
}

// LooksLikeJSON reports whether an LLM reply is raw JSON (e.g., an echoed tool response like {"ok":true}).
func LooksLikeJSON(s string) bool {
	t := strings.TrimSpace(s)
	if len(t) < 2 {
		return false
	}
	if (t[0] == '{' && t[len(t)-1] == '}') || (t[0] == '[' && t[len(t)-1] == ']') {
		return json.Valid([]byte(t))
	}
	return false
}
