import os
from dataclasses import dataclass

DEFAULT_NER_MODEL = "Davlan/xlm-roberta-base-ner-hrl"
DEFAULT_EMBEDDING_MODEL = "sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2"
MAX_UPLOAD_BYTES = 20 * 1024 * 1024
CHUNK_CHARACTERS = 600
CHUNK_OVERLAP = 80


def bounded_int(name: str, default: int, minimum: int, maximum: int) -> int:
    try:
        value = int(os.getenv(name, str(default)))
    except ValueError:
        return default
    return value if minimum <= value <= maximum else default


def bounded_name(name: str, default: str, maximum: int = 200) -> str:
    value = os.getenv(name, "").strip()
    return value if value and len(value) <= maximum else default


@dataclass(frozen=True)
class Settings:
    ner_model: str
    embedding_model: str
    device: str
    max_chunks: int
    max_text_bytes: int


def settings() -> Settings:
    return Settings(
        ner_model=bounded_name("NER_MODEL", DEFAULT_NER_MODEL),
        embedding_model=bounded_name("EMBEDDING_MODEL", DEFAULT_EMBEDDING_MODEL),
        device=bounded_name("AI_DEVICE", "cpu", 32),
        max_chunks=bounded_int("AI_MAX_CHUNKS", 64, 1, 256),
        max_text_bytes=bounded_int("AI_MAX_TEXT_BYTES", 1048576, 1024, 4194304),
    )
