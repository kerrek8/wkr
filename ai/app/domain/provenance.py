from typing import Any


def source_references(value: Any) -> list[dict[str, Any]]:
    """Keep only caller-supplied source references; never invent provenance."""
    if not isinstance(value, list):
        return []
    references: list[dict[str, Any]] = []
    for item in value[:100]:
        if not isinstance(item, dict):
            continue
        identifier = item.get("id", item.get("source_id", item.get("document_id", item.get("uri"))))
        if not isinstance(identifier, (str, int)) or isinstance(identifier, bool) or not str(identifier).strip() or len(str(identifier)) > 200:
            continue
        reference = {"id": str(identifier)}
        for key in ("title", "uri", "chunk_id"):
            field = item.get(key)
            maximum = 2000 if key == "uri" else 500
            if isinstance(field, str) and field:
                reference[key] = field[:maximum]
        for key in ("document_id", "attachment_id", "research_card_id", "chunk_number"):
            field = item.get(key)
            if isinstance(field, int) and not isinstance(field, bool) and field >= 0:
                reference[key] = field
        references.append(reference)
    return references
