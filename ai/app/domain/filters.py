import re
from datetime import date
from typing import Any

from .contracts import ALLOWED_STATUSES


def valid_date(value: Any) -> bool:
    if not isinstance(value, str):
        return False
    try:
        date.fromisoformat(value)
    except ValueError:
        return False
    return True


def validated_filters(value: Any) -> dict[str, str]:
    if not isinstance(value, dict):
        return {}
    filters: dict[str, str] = {}
    if isinstance(value.get("q"), str) and value["q"].strip():
        filters["q"] = value["q"].strip()[:500]
    if isinstance(value.get("status"), str) and value["status"] in ALLOWED_STATUSES:
        filters["status"] = value["status"]
    for key in ("date_from", "date_to"):
        if valid_date(value.get(key)):
            filters[key] = value[key]
    if "date_from" in filters and "date_to" in filters and filters["date_from"] > filters["date_to"]:
        filters.pop("date_from")
        filters.pop("date_to")
    return filters


def deterministic_filters(query: str) -> dict[str, str]:
    filters: dict[str, str] = {}
    statuses = re.findall(r"\b(?:draft|in_review|approved|archived)\b", query.lower())
    if statuses:
        filters["status"] = statuses[0]
    dates = re.findall(r"\b\d{4}-\d{2}-\d{2}\b", query)
    valid_dates = [value for value in dates if valid_date(value)]
    if valid_dates:
        filters["date_from" if "date_from" not in filters else "date_to"] = valid_dates[0]
    if len(valid_dates) > 1:
        filters["date_to"] = valid_dates[1]
    if "date_from" in filters and "date_to" in filters and filters["date_from"] > filters["date_to"]:
        filters.pop("date_from")
        filters.pop("date_to")
    if not filters:
        filters["q"] = query[:500]
    return filters
