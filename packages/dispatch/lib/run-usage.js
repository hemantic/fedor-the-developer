/**
 * Best-effort extract of token usage from an SDK wait()/stream payload.
 * @param {any} result
 * @returns {{ input?: number, output?: number } | null}
 */
export function extractUsage(result) {
  if (!result || typeof result !== 'object') {
    return null;
  }
  const candidates = [
    result.usage,
    result.tokenUsage,
    result.tokens,
    result.result?.usage,
    result.response?.usage,
  ];
  for (const usage of candidates) {
    if (!usage || typeof usage !== 'object') {
      continue;
    }
    const input = Number(
      usage.input ?? usage.inputTokens ?? usage.promptTokens ?? usage.prompt_tokens,
    );
    const output = Number(
      usage.output ?? usage.outputTokens ?? usage.completionTokens ?? usage.completion_tokens,
    );
    const parsed = {};
    if (Number.isFinite(input) && input >= 0) {
      parsed.input = input;
    }
    if (Number.isFinite(output) && output >= 0) {
      parsed.output = output;
    }
    if (parsed.input != null || parsed.output != null) {
      return parsed;
    }
  }
  return null;
}
