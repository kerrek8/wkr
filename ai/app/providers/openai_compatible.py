import json
import math
import os
import ssl
import threading
import time
import urllib.error
import urllib.request
import uuid
from typing import Any
from urllib.parse import urlencode

from fastapi import HTTPException

from ..domain.errors import error_detail

MAX_PROVIDER_RESPONSE_BYTES = 4 * 1024 * 1024
MAX_OAUTH_RESPONSE_BYTES = 64 * 1024
TOKEN_REFRESH_EARLY_SECONDS = 60

_gigachat_lock = threading.Lock()
_gigachat_cached_token = ""
_gigachat_cached_expires_at = 0.0
_gigachat_cached_config: tuple[str, str, str] | None = None


def _timeout_seconds() -> float:
    try:
        timeout = float(os.getenv("LLM_TIMEOUT_SECONDS", "30"))
    except ValueError:
        timeout = 30.0
    if not math.isfinite(timeout):
        timeout = 30.0
    return min(max(timeout, 1.0), 120.0)


def _gigachat_ssl_context() -> ssl.SSLContext | None:
    # TLS verification is disabled only for an explicit compatibility override.
    verify = os.getenv("GIGACHAT_VERIFY_SSL", "true").strip().lower()
    if verify not in {"0", "false", "no", "off"}:
        return None
    context = ssl.create_default_context()
    context.check_hostname = False
    context.verify_mode = ssl.CERT_NONE
    return context


def _urlopen(request: urllib.request.Request, timeout: float, context: ssl.SSLContext | None = None) -> Any:
    if context is None:
        return urllib.request.urlopen(request, timeout=timeout)
    return urllib.request.urlopen(request, timeout=timeout, context=context)


def _gigachat_access_token(timeout: float, context: ssl.SSLContext | None = None) -> str:
    global _gigachat_cached_token, _gigachat_cached_expires_at, _gigachat_cached_config

    auth_key = os.getenv("GIGACHAT_AUTH_KEY", "").strip()
    if not auth_key:
        raise HTTPException(status_code=503, detail=error_detail("provider_not_configured", "AI provider is not configured"))
    oauth_url = os.getenv("GIGACHAT_OAUTH_URL", "https://ngw.devices.sberbank.ru:9443/api/v2/oauth").rstrip("/")
    scope = os.getenv("GIGACHAT_SCOPE", "GIGACHAT_API_PERS")
    config = (auth_key, oauth_url, scope)
    with _gigachat_lock:
        now = time.time()
        if _gigachat_cached_config == config and _gigachat_cached_token and _gigachat_cached_expires_at - TOKEN_REFRESH_EARLY_SECONDS > now:
            return _gigachat_cached_token
        request = urllib.request.Request(
            oauth_url,
            data=urlencode({"scope": scope}).encode("ascii"),
            headers={
                "Authorization": f"Basic {auth_key}",
                "Content-Type": "application/x-www-form-urlencoded",
                "Accept": "application/json",
                "RqUID": str(uuid.uuid4()),
            },
            method="POST",
        )
        try:
            with _urlopen(request, timeout, context) as response:
                body = response.read(MAX_OAUTH_RESPONSE_BYTES + 1)
        except urllib.error.HTTPError as error:
            raise HTTPException(status_code=503, detail=error_detail("provider_unavailable", "AI provider authorization failed")) from error
        except (urllib.error.URLError, OSError, TimeoutError) as error:
            raise HTTPException(status_code=503, detail=error_detail("provider_unavailable", "AI provider authorization is unavailable")) from error
        if len(body) > MAX_OAUTH_RESPONSE_BYTES:
            raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider authorization response is too large"))
        try:
            token_data = json.loads(body)
            token = token_data["access_token"]
            expires_at = float(token_data["expires_at"]) / 1000.0
        except (UnicodeDecodeError, ValueError, TypeError, KeyError) as error:
            raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider authorization response is invalid")) from error
        if not isinstance(token, str) or not token.strip() or not math.isfinite(expires_at) or expires_at <= now + TOKEN_REFRESH_EARLY_SECONDS:
            raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider authorization response is invalid"))
        _gigachat_cached_token = token
        _gigachat_cached_expires_at = expires_at
        _gigachat_cached_config = config
        return token


def provider_json(path: str, payload: dict[str, Any]) -> dict[str, Any]:
    ssl_context = None
    timeout = _timeout_seconds()
    provider = os.getenv("LLM_PROVIDER", "openai_compatible").strip().lower()
    if provider == "gigachat":
        base_url = os.getenv("GIGACHAT_API_URL", "https://api.giga.chat").rstrip("/")
        ssl_context = _gigachat_ssl_context()
        api_key = _gigachat_access_token(timeout, ssl_context)
        url = f"{base_url}/v1/{path.lstrip('/')}"
    elif provider == "openai_compatible":
        base_url = os.getenv("LLM_BASE_URL", "").rstrip("/")
        api_key = os.getenv("LLM_API_KEY", "")
        if not base_url or not api_key:
            raise HTTPException(status_code=503, detail=error_detail("provider_not_configured", "AI provider is not configured"))
        url = f"{base_url}/{path.lstrip('/')}"
    else:
        raise HTTPException(status_code=503, detail=error_detail("provider_not_configured", "AI provider is not configured"))
    request = urllib.request.Request(
        url,
        data=json.dumps(payload).encode("utf-8"),
        headers={"Content-Type": "application/json", "Authorization": f"Bearer {api_key}"},
        method="POST",
    )
    try:
        with _urlopen(request, timeout, ssl_context) as response:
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


def effective_model_name() -> str:
    model = os.getenv("LLM_MODEL", "default").strip() or "default"
    if os.getenv("LLM_PROVIDER", "openai_compatible").strip().lower() == "gigachat" and model == "default":
        return "GigaChat-3-Ultra"
    return model


def provider_completion(prompt: str) -> str:
    model = effective_model_name()
    data = provider_json(
        "chat/completions",
        {"model": model, "temperature": 0, "messages": [{"role": "user", "content": prompt}]},
    )
    try:
        content = data["choices"][0]["message"]["content"]
    except (KeyError, IndexError, TypeError) as error:
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned no completion")) from error
    if not isinstance(content, str) or not content.strip():
        raise HTTPException(status_code=502, detail=error_detail("provider_invalid_response", "AI provider returned an empty completion"))
    return content.strip()
