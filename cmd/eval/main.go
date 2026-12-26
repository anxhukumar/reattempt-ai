package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/anxhukumar/reattempt-ai/internal/config"
	"github.com/anxhukumar/reattempt-ai/internal/eval"
	"github.com/anxhukumar/reattempt-ai/internal/llm"
)

func main() {
	var (
		datasetPath    = flag.String("dataset", "project-info/sample_conversations.jsonl", "Path to sample_conversations.jsonl")
		outPath        = flag.String("out", "eval_results.jsonl", "Checkpoint/output JSONL path (resumes automatically)")
		baseURL        = flag.String("base-url", os.Getenv("EVAL_LLM_BASE_URL"), "BYO OpenAI-compatible base URL")
		apiKey         = flag.String("api-key", os.Getenv("EVAL_LLM_API_KEY"), "BYO LLM API key")
		model          = flag.String("model", os.Getenv("EVAL_LLM_MODEL"), "BYO LLM model name")
		inputUSDPer1M  = flag.Float64("input-price", 0.30, "Reference input USD per 1M tokens for ₹/rescue calculation")
		outputUSDPer1M = flag.Float64("output-price", 2.50, "Reference output USD per 1M tokens for ₹/rescue calculation")
		usdToINR       = flag.Float64("usd-inr", 85.0, "USD to INR exchange rate")
		limit          = flag.Int("limit", 0, "Max conversations to run (0 = all 300)")
		stratified     = flag.Bool("stratified", true, "When --limit > 0, sample evenly across all gold actions")
		rpm            = flag.Int("rpm", 12, "Max conversations/turns pacing per minute for free tiers")
	)
	flag.Parse()

	if *baseURL == "" || *apiKey == "" || *model == "" {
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

	completed := loadCompleted(*outPath)
	outFile, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		log.Fatalf("open checkpoint file: %v", err)
	}
	defer outFile.Close()

	llmClient := llm.NewOpenAICompatClient(config.LLMProviderConfig{
		Name:           "byo-eval",
		BaseURL:        *baseURL,
		APIKey:         *apiKey,
		Model:          *model,
		InputUSDPer1M:  *inputUSDPer1M,
		OutputUSDPer1M: *outputUSDPer1M,
	}, *usdToINR)

	delay := time.Duration(0)
	if *rpm > 0 {
		delay = time.Minute / time.Duration(*rpm)
	}

	fmt.Printf("Running G1 Eval on %d samples (already checkpointed: %d) using model=%s\n", len(samples), len(completed), *model)

	for i, s := range samples {
		if _, done := completed[s.ConversationID]; done {
			continue
		}
		res := eval.EvaluateOne(context.Background(), s, llmClient)
		completed[s.ConversationID] = res

		line, _ := json.Marshal(res)
		_, _ = outFile.Write(append(line, '\n'))

		status := "PASS"
		if !res.Passed {
			status = "FAIL (" + res.FailureReason + ")"
		}
		fmt.Printf("[%d/%d] %s [%s/%s] %s | ₹%.4f\n", i+1, len(samples), s.ConversationID, s.Language, s.Gold.Action, status, res.CostINR)

		if len(s.CustomerTurns) > 0 && delay > 0 && i < len(samples)-1 {
			time.Sleep(delay)
		}
	}

	printSummary(samples, completed)
}

func loadCompleted(path string) map[string]eval.CaseResult {
	out := make(map[string]eval.CaseResult)
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r eval.CaseResult
		if err := json.Unmarshal([]byte(strings.TrimSpace(sc.Text())), &r); err == nil && r.ConversationID != "" {
			out[r.ConversationID] = r
		}
	}
	return out
}

func printSummary(samples []eval.SampleConversation, results map[string]eval.CaseResult) {
	var total, passed, rescued int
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
		if r.Rescued {
			rescued++
		}
	}

	acc := 0.0
	if total > 0 {
		acc = (float64(passed) / float64(total)) * 100.0
	}
	costPerRescue := 0.0
	if rescued > 0 {
		costPerRescue = totalCost / float64(rescued)
	}

	fmt.Println("\n================ G1 EVAL REPORT ================")
	fmt.Printf("Total Evaluated : %d\n", total)
	fmt.Printf("Outcome Accuracy: %d/%d (%.2f%%)\n", passed, total, acc)
	fmt.Printf("Rescued Cases   : %d\n", rescued)
	fmt.Printf("Total LLM Spend : ₹%.4f\n", totalCost)
	fmt.Printf("Cost / Rescue   : ₹%.4f (target <= ₹10.00)\n", costPerRescue)

	fmt.Println("\nBy Action:")
	for act, n := range byActionTot {
		fmt.Printf("  %-16s %d/%d (%.1f%%)\n", act, byActionPass[act], n, float64(byActionPass[act])/float64(n)*100)
	}
	fmt.Println("\nBy Language:")
	for lang, n := range byLangTot {
		fmt.Printf("  %-10s %d/%d (%.1f%%)\n", lang, byLangPass[lang], n, float64(byLangPass[lang])/float64(n)*100)
	}
}
