package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/eval"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
)

func main() {
	var (
		datasetPath    = flag.String("dataset", "test/sample_conversations.jsonl", "Path to sample_conversations.jsonl")
		outPath        = flag.String("out", "test/eval_results.jsonl", "Checkpoint/output JSONL path (resumes automatically)")
		baseURL        = flag.String("base-url", os.Getenv("EVAL_LLM_BASE_URL"), "BYO OpenAI-compatible base URL")
		apiKey         = flag.String("api-key", os.Getenv("EVAL_LLM_API_KEY"), "BYO LLM API key")
		model          = flag.String("model", os.Getenv("EVAL_LLM_MODEL"), "BYO LLM model name")
		inputUSDPer1M  = flag.Float64("input-price", 0.0, "Reference input USD per 1M tokens for ₹/rescue calculation")
		outputUSDPer1M = flag.Float64("output-price", 0.0, "Reference output USD per 1M tokens for ₹/rescue calculation")
		usdToINR       = flag.Float64("usd-inr", 93.0, "USD to INR exchange rate")
		limit          = flag.Int("limit", 0, "Max conversations to run (0 = all 300)")
		stratified     = flag.Bool("stratified", true, "When --limit > 0, sample evenly across all gold actions")
		rpm            = flag.Int("rpm", 6, "Max customer turns per minute for free-tier pacing (0 = unlimited)")
		retryFailed    = flag.Bool("retry-failed", false, "Re-run previously failed cases from checkpoint file")
	)
	flag.Parse()

	cleanBaseURL := strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	cleanAPIKey := strings.TrimSpace(*apiKey)
	cleanModel := strings.TrimSpace(*model)

	if cleanBaseURL == "" || cleanAPIKey == "" || cleanModel == "" {
		log.Fatalf("BYO LLM credentials required: set --base-url, --api-key, --model (or EVAL_LLM_BASE_URL / EVAL_LLM_API_KEY / EVAL_LLM_MODEL)")
	}

	samples, err := eval.LoadDataset(*datasetPath)
	if err != nil {
		log.Fatalf("load dataset: %v", err)
	}
	if *limit > 0 {
		if *stratified {
			samples = eval.SelectStratified(samples, *limit)
		} else if *limit < len(samples) {
			samples = samples[:*limit]
		}
	}

	completed := loadCompleted(*outPath, *retryFailed)
	outFile, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Fatalf("open checkpoint file: %v", err)
	}
	defer outFile.Close()

	llmClient := llm.NewOpenAICompatClient(config.LLMProviderConfig{
		Name:           "byo-eval",
		BaseURL:        cleanBaseURL,
		APIKey:         cleanAPIKey,
		Model:          cleanModel,
		InputUSDPer1M:  *inputUSDPer1M,
		OutputUSDPer1M: *outputUSDPer1M,
	}, *usdToINR)

	turnDelay := time.Duration(0)
	if *rpm > 0 {
		turnDelay = time.Minute / time.Duration(*rpm)
	}

	fmt.Printf("Running G1 Eval on %d samples (already checkpointed: %d) using model=%s (turn_delay=%s)\n",
		len(samples), len(completed), cleanModel, turnDelay)

	for i, s := range samples {
		if _, done := completed[s.ConversationID]; done {
			continue
		}

		res := runWithRateLimitRetry(s, llmClient, turnDelay)

		// Do not poison the checkpoint file with transient API/rate-limit errors.
		if !res.InfraError {
			completed[s.ConversationID] = res
			line, _ := json.Marshal(res)
			_, _ = outFile.Write(append(line, '\n'))
		}

		status := "PASS"
		if !res.Passed {
			status = "FAIL (" + res.FailureReason + ")"
		}
		fmt.Printf("[%d/%d] %s [%s/%s] %s | ₹%.4f\n", i+1, len(samples), s.ConversationID, s.Language, s.Gold.Action, status, res.CostINR)
	}

	printSummary(samples, completed)
}

func runWithRateLimitRetry(s eval.SampleConversation, llmClient llm.Client, turnDelay time.Duration) eval.CaseResult {
	const maxAttempts = 3
	var res eval.CaseResult

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		timeout := 2*time.Minute + time.Duration(len(s.CustomerTurns))*turnDelay
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		res = eval.EvaluateOne(ctx, s, llmClient, turnDelay)
		cancel()

		if !res.InfraError || !isRateLimitError(res.FailureReason) || attempt == maxAttempts {
			return res
		}
		backoff := time.Duration(attempt) * 15 * time.Second
		fmt.Printf("  -> rate-limited on %s (attempt %d/%d), waiting %s before retry...\n",
			s.ConversationID, attempt, maxAttempts, backoff)
		time.Sleep(backoff)
	}
	return res
}

func isRateLimitError(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "429") ||
		strings.Contains(m, "rate_limit") ||
		strings.Contains(m, "rate limit") ||
		strings.Contains(m, "too many requests") ||
		strings.Contains(m, "resource_exhausted") ||
		strings.Contains(m, "quota")
}

func loadCompleted(path string, retryFailed bool) map[string]eval.CaseResult {
	out := make(map[string]eval.CaseResult)
	f, err := os.Open(path) // #nosec G304 -- path comes from a CLI flag
	if err != nil {
		return out
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r eval.CaseResult
		if err := json.Unmarshal([]byte(strings.TrimSpace(sc.Text())), &r); err != nil || r.ConversationID == "" {
			continue
		}
		if r.InfraError {
			continue
		}
		if retryFailed && !r.Passed {
			delete(out, r.ConversationID)
			continue
		}
		out[r.ConversationID] = r
	}
	return out
}

func printSummary(samples []eval.SampleConversation, results map[string]eval.CaseResult) {
	var total, passed, resolved int
	var totalCost float64
	byActionPass := map[string]int{}
	byActionTot := map[string]int{}
	byLangPass := map[string]int{}
	byLangTot := map[string]int{}

	for _, s := range samples {
		r, ok := results[s.ConversationID]
		if !ok {
			continue
		}
		total++
		totalCost += r.CostINR
		byActionTot[r.ExpectedAction]++
		byLangTot[r.Language]++
		if r.Passed {
			passed++
			byActionPass[r.ExpectedAction]++
			byLangPass[r.Language]++
		}
		if r.Resolved {
			resolved++
		}
	}

	acc := 0.0
	if total > 0 {
		acc = (float64(passed) / float64(total)) * 100.0
	}
	costPerRescue := 0.0
	if resolved > 0 {
		costPerRescue = totalCost / float64(resolved)
	}

	fmt.Println("\n================ EVAL REPORT ================")
	fmt.Printf("Total Evaluated : %d\n", total)
	fmt.Printf("Outcome Accuracy: %d/%d (%.2f%%)\n", passed, total, acc)
	fmt.Printf("Resolved Cases   : %d\n", resolved)
	fmt.Printf("Total LLM Spend : ₹%.4f\n", totalCost)
	fmt.Printf("Cost / Rescue   : ₹%.4f (target <= ₹10.00)\n", costPerRescue)

	actions := sortedKeys(byActionTot)
	fmt.Println("\nBy Action:")
	for _, act := range actions {
		n := byActionTot[act]
		fmt.Printf("  %-16s %d/%d (%.1f%%)\n", act, byActionPass[act], n, float64(byActionPass[act])/float64(n)*100)
	}

	langs := sortedKeys(byLangTot)
	fmt.Println("\nBy Language:")
	for _, lang := range langs {
		n := byLangTot[lang]
		fmt.Printf("  %-10s %d/%d (%.1f%%)\n", lang, byLangPass[lang], n, float64(byLangPass[lang])/float64(n)*100)
	}
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
