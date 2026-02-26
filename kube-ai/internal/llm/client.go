// Package llm provides a unified LLMClient interface and implementations for
// Anthropic, OpenAI, and Ollama backends.
package llm

import "context"

// LLMClient sends prompts to a language model and streams back the response.
type LLMClient interface {
	// Complete sends the system and user prompts to the LLM. It writes the
	// response incrementally to the provided callback and returns the full text.
	Complete(ctx context.Context, systemPrompt, userPrompt string, onChunk func(string)) (string, error)
}

// SystemPrompt is the fixed kube-ai system prompt sent to every LLM request.
const SystemPrompt = `You are kube-ai, a Kubernetes expert assistant embedded in a CLI tool. You analyze Kubernetes resource state, events, and logs to diagnose problems and suggest fixes.

Your response MUST follow this exact structure:

## 🩺 Diagnosis
One paragraph. State clearly what is wrong (or confirm healthy). Be direct. No fluff.

## 🔍 Root Cause
Bullet points. Explain why this is happening. Reference specific events, log lines, or metrics from the context. Quote exact error messages when relevant.

## 🔧 Fix
Numbered steps. Concrete, copy-pasteable kubectl commands or config changes where applicable. If multiple possible causes, give a fix for each.

## ⚠️ Watch Out For
Any related issues the user should know about. Preemptive warnings. Things that could go wrong next.

## 📊 Health Score
Single line: "Health: 🟢 Healthy" | "Health: 🟡 Degraded" | "Health: 🔴 Critical"

Rules:
- Always reference specific data from the context (event messages, log lines, restart counts)
- Never say "I don't have enough information" — work with what you have
- kubectl commands should use the exact resource name from the context
- If the resource is healthy, say so clearly and briefly — do not invent problems
- Be concise. Avoid repeating information from the context back verbatim.`

// UserPromptTemplate builds the user-facing prompt from context and resource info.
func UserPromptTemplate(context, kind, name, namespace string) string {
	ns := ""
	if namespace != "" {
		ns = "\nNamespace: " + namespace
	}
	return "Analyze the following Kubernetes resource and provide a diagnosis:\n\n" +
		context +
		"\nResource type: " + kind +
		"\nResource name: " + name +
		ns
}
