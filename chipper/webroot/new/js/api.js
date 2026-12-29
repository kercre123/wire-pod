const maxKeepalive = 60000;

export class APIError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

async function request(method, path, { body, type, signal } = {}) {
  const options = { method, signal, headers: {} };
  if (body !== undefined) {
    options.body = body;
    options.headers["Content-Type"] = type;
  }
  if (method !== "GET") {
    options.keepalive = !body || body.length < maxKeepalive;
  }
  let response;
  try {
    response = await fetch("/api/v1" + path, options);
  } catch (e) {
    if (e.name === "AbortError") {
      throw e;
    }
    throw new APIError("unreachable", "can't reach wire-pod");
  }
  if (response.status === 204) {
    return null;
  }
  const result = await response.json().catch(() => null);
  if (!response.ok) {
    throw new APIError(result?.error?.code || "unknown", result?.error?.message || response.statusText);
  }
  return result;
}

const sendJSON = (method) => (path, body) => request(method, path, body === undefined ? {} : { body: JSON.stringify(body), type: "application/json" });

export const get = (path, signal) => request("GET", path, { signal });
export const post = sendJSON("POST");
export const put = sendJSON("PUT");
export const patch = sendJSON("PATCH");
export const del = sendJSON("DELETE");
export const postFile = (path, file) => request("POST", path, { body: file, type: file.type });

export function robotAPI(esn) {
  const path = (name) => `/robots/${encodeURIComponent(esn)}/${name}`;
  return {
    esn,
    url: (name) => "/api/v1" + path(name),
    get: (name, signal) => get(path(name), signal),
    post: (name, body) => post(path(name), body),
    put: (name, body) => put(path(name), body),
    patch: (name, body) => patch(path(name), body),
    del: (name) => del(path(name)),
    postFile: (name, file) => postFile(path(name), file),
  };
}
