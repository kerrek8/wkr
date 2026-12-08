import json
import math
import os
import urllib.error
import urllib.request
from typing import Any

from fastapi import HTTPException

from ..domain.errors import error_detail

MAX_PROVIDER_RESPONSE_BYTES = 4 * 1024 * 1024


def provider_json(path: str, payload: dict[str, Any]) -> dict[str, Any]:
    base_url = os.getenv("LLM_BASE_URL", "").rstrip("/")
    api_key = os.getenv("LLM_API_KEY", "")
    if not base_url or not api_key:
        raise HTTPException(status_code=503, detail=error_detail("provider_not_configured", "AI provider is not configured"))
    try:
        timeout = float(os.getenv("LLM_TIMEOUT_SECONDS", "30"))
    except ValueError:
        timeout = 30.0
    if not math.isfinite(timeout):
        timeout = 30.0
    timeout = min(max(timeout, 1.0), 120.0)
    request = urllib.request.Request(
        f"{base_url}/{path.lstrip('/')}",
        data=json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {api_key}"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            body = response.read(MAX_PROVIDER_RESPONSE_BYTES + 1)
    except urllib.error.HTTPError as error:
        raise HTTPException(status_code=503, detail=error_detail("provider_unavailable", "AI provider returned an error")) from error
    except (urllib.error.URLError, OSError, TimeoutError) as error:
        raise HTTPException(status_code=503, detail=error_detail("provider_unavailable", "AI provider is unavailable")) from error
    if len(body) > MAX_PROVIDER_RESPONSE_BYTES:
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider response is too large"))
    try:
        value = json.loads(body)
    except (UnicodeDecodeError, ValueError) as error:
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned invalid JSON")) from error
    if not isinstance(value, dict):
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned an invalid object"))
    return value


def provider_completion(prompt: str) -> str:
    data = provider_json(
        "chat/completions",
        {"model": os.getenv("LLM_MODEL", "default"), "temperature": 0, "messages": [{"role": "user", "content": prompt}]},
    )
    try:
        content = data["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError) as error:
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned no completion")) from error
    if not isinstance(content, str) or not content.strip():
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned an empty completion"))
    return content.strip()
