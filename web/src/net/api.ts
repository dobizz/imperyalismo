/** A refusal by the server. The code is one of a fixed set, or "internal". */
export class ApiError extends Error {
  constructor(readonly code: string) {
    super(`the server answered ${code}`);
  }
}

/** Calls the REST API and returns the answer. The caller names the type that the server promises. */
export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!response.ok) {
    // A proxy in between may answer with something other than JSON.
    const answer: { error?: unknown } | null = await response.json().catch(() => null);
    throw new ApiError(typeof answer?.error === "string" ? answer.error : "internal");
  }
  return response.status === 204 ? (undefined as T) : response.json();
}
