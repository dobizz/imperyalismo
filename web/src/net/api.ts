/** A refusal by the server. The code is one of a fixed set, or "internal". */
import { t } from "../i18n";
export class ApiError extends Error {
  constructor(
    readonly code: string,
    /** How many seconds the server asks the client to wait, if it named a time. */
    readonly retryAfter?: number,
  ) {
    super(t("app.theServerAnswered", { code }));
  }
}

/** Calls the REST API and returns the answer. The caller names the type that the server promises. */
export async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(path, {
    method,
    signal,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    // A proxy in between may answer with something other than JSON.
    const answer: { error?: unknown } | null = await response.json().catch(() => null);
    const wait = response.headers.get(t("app.retryAfter"));
    throw new ApiError(
      typeof answer?.error === "string" ? answer.error : "internal",
      wait && /^\d+$/.test(wait) ? Number(wait) : undefined,
    );
  }
  return response.status === 204 ? (undefined as T) : response.json();
}
