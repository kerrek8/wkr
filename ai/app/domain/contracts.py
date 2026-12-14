import math
from typing import Annotated, Any, Literal

from pydantic import BaseModel, ConfigDict, Field, StrictFloat, StrictInt, model_validator


CONCLUSION_PIPELINE_VERSION = "conclusion-draft-v2"
NL_SEARCH_PIPELINE_VERSION = "nl-search-v2"
DOCUMENT_PIPELINE_VERSION = "document-ner-v1"
IMPORT_ENTITY_PIPELINE_VERSION = "import-entity-ner-v1"
EMBEDDING_PIPELINE_VERSION = "embedding-v1"
RETRIEVAL_PIPELINE_VERSION = "retrieval-v1"
RAG_PIPELINE_VERSION = "rag-v2"
EMBEDDING_DIMENSIONS = 384
ALLOWED_STATUSES = {"draft", "in_review", "approved", "archived"}
ALLOWED_SEARCH_FIELDS = {"q", "status", "date_from", "date_to"}


class ConclusionDraftRequest(BaseModel):
    research_card_id: int = Field(gt=0)
    context: dict[str, Any] = Field(default_factory=dict)


class NLSearchRequest(BaseModel):
    query: str = Field(min_length=1, max_length=1000)


class EmbeddingRequest(BaseModel):
    text: str = Field(min_length=1, max_length=100_000)
    source: dict[str, Any] | None = None


class EmbeddingBatchRequest(BaseModel):
    texts: list[str] = Field(min_length=1, max_length=256)

    @model_validator(mode="after")
    def bounded_texts(self) -> "EmbeddingBatchRequest":
        if any(not text.strip() or len(text) > 100_000 for text in self.texts):
            raise ValueError("Embedding texts are empty or too large")
        return self


class RAGSource(BaseModel):
    id: str = Field(min_length=1, max_length=200)
    text: str = Field(min_length=1, max_length=100_000)
    title: str | None = Field(default=None, max_length=500)
    provenance: dict[str, Any] | None = None


class RAGSearchRequest(BaseModel):
    query: str = Field(min_length=1, max_length=10_000)
    sources: list[RAGSource] = Field(default_factory=list, max_length=100)
    top_k: int = Field(default=5, ge=1, le=20)

    @model_validator(mode="after")
    def bounded_sources(self) -> "RAGSearchRequest":
        if len({source.id for source in self.sources}) != len(self.sources):
            raise ValueError("Source identifiers must be unique")
        if sum(len(source.text.encode("utf-8")) for source in self.sources) > 262144:
            raise ValueError("Source context exceeds its limit")
        return self


class NEREntity(BaseModel):
    model_config = ConfigDict(extra="ignore", strict=True)

    type: Literal["PER", "ORG", "LOC", "MISC"]
    value: str = Field(min_length=1, max_length=600)
    normalized_value: str = Field(min_length=1, max_length=600)
    chunk_id: str = Field(min_length=1, max_length=200)
    start: int = Field(ge=0)
    end: int = Field(gt=0)

    @model_validator(mode="after")
    def ordered_offsets(self) -> "NEREntity":
        if self.end <= self.start:
            raise ValueError("Entity end must follow start")
        return self


FiniteNumber = StrictFloat | StrictInt


class EmbeddingResponse(BaseModel):
    status: Literal["succeeded"] = "succeeded"
    pipeline_version: Literal["embedding-v1"] = EMBEDDING_PIPELINE_VERSION
    model: str
    dimensions: Literal[384] = EMBEDDING_DIMENSIONS
    embedding: list[FiniteNumber] = Field(min_length=384, max_length=384)
    sources: list[dict[str, Any]] = Field(default_factory=list)
    provenance: dict[str, Any] = Field(default_factory=dict)

    @model_validator(mode="after")
    def finite_vector(self) -> "EmbeddingResponse":
        if any(not math.isfinite(value) for value in self.embedding):
            raise ValueError("Embedding must contain finite values")
        return self


class EmbeddingBatchResponse(BaseModel):
    status: Literal["succeeded"] = "succeeded"
    pipeline_version: Literal["embedding-v1"] = EMBEDDING_PIPELINE_VERSION
    model: str
    dimensions: Literal[384] = EMBEDDING_DIMENSIONS
    embeddings: list[list[FiniteNumber]] = Field(min_length=1, max_length=256)

    @model_validator(mode="after")
    def finite_vectors(self) -> "EmbeddingBatchResponse":
        if any(len(vector) != EMBEDDING_DIMENSIONS or any(not math.isfinite(value) for value in vector) for vector in self.embeddings):
            raise ValueError("Embedding batch contains an invalid vector")
        return self


class DocumentProcessRequest(BaseModel):
    import_file_id: int = Field(gt=0)
    file_name: str = Field(min_length=1, max_length=255)
    mime_type: str = Field(min_length=1, max_length=200)
    sha256: str = Field(pattern=r"^[a-fA-F0-9]{64}$")


class ImportEntitySpan(BaseModel):
    model_config = ConfigDict(extra="forbid", strict=True)

    type: Literal["PER", "ORG", "LOC", "MISC"]
    value: str = Field(min_length=1, max_length=600)
    normalized_value: str = Field(min_length=1, max_length=600)
    start: int = Field(ge=0)
    end: int = Field(gt=0)

    @model_validator(mode="after")
    def ordered_offsets(self) -> "ImportEntitySpan":
        if self.end <= self.start:
            raise ValueError("Entity end must follow start")
        return self


class ImportEntityRequest(BaseModel):
    import_file_id: int = Field(gt=0)
    file_name: str = Field(min_length=1, max_length=255)
    mime_type: str = Field(min_length=1, max_length=200)
    sha256: str = Field(pattern=r"^[a-fA-F0-9]{64}$")


class ImportEntityResponse(BaseModel):
    status: Literal["succeeded", "partial"] = "succeeded"
    pipeline_version: Literal["import-entity-ner-v1"] = IMPORT_ENTITY_PIPELINE_VERSION
    model: str
    ner_model: str
    file_name: str
    mime_type: str
    sha256: str
    import_file_id: int = Field(gt=0)
    entities: list[ImportEntitySpan] = Field(default_factory=list, max_length=2048)
    warnings: list[str] = Field(default_factory=list)
    provenance: dict[str, Any]


class DocumentChunk(BaseModel):
    id: str
    chunk_number: int = Field(ge=0)
    text: str = Field(min_length=1, max_length=600)
    char_start: int = Field(ge=0)
    char_end: int = Field(gt=0)
    content_hash: str = Field(pattern=r"^[a-f0-9]{64}$")
    embedding: list[FiniteNumber] = Field(min_length=384, max_length=384)
    entities: list[NEREntity] = Field(default_factory=list)
    provenance: dict[str, Any]

    @model_validator(mode="after")
    def valid_chunk(self) -> "DocumentChunk":
        if self.char_end - self.char_start != len(self.text):
            raise ValueError("Invalid chunk offsets")
        if any(not math.isfinite(value) for value in self.embedding):
            raise ValueError("Embedding must contain finite values")
        if any(entity.chunk_id != self.id or entity.end > len(self.text) for entity in self.entities):
            raise ValueError("Invalid entity reference")
        return self


class DocumentProcessResponse(BaseModel):
    status: Literal["succeeded"] = "succeeded"
    pipeline_version: Literal["document-ner-v1"] = DOCUMENT_PIPELINE_VERSION
    model: str
    ner_model: str
    embedding_model: str
    dimensions: Literal[384] = EMBEDDING_DIMENSIONS
    file_name: str
    mime_type: str
    sha256: str
    content_hash: str
    chunks: list[DocumentChunk] = Field(min_length=1, max_length=256)
    entities: list[NEREntity] = Field(default_factory=list)
    warnings: list[str] = Field(default_factory=list)
    provenance: dict[str, Any]


class RetrievalRequest(BaseModel):
    query: str = Field(min_length=1, max_length=10_000)
    research_card_id: int | None = Field(default=None, gt=0)
    limit: int = Field(default=5, ge=1, le=20)


class RetrievalSource(RAGSource):
    rank: int = Field(ge=1, le=20)
    distance: Annotated[float, Field(allow_inf_nan=False)]
    research_card_id: int = Field(gt=0)
    attachment_id: int | None = Field(default=None, gt=0)
    generated_document_id: int | None = Field(default=None, gt=0)
    chunk_number: int = Field(ge=0)


class RetrievalResponse(BaseModel):
    status: Literal["succeeded"] = "succeeded"
    pipeline_version: Literal["retrieval-v1"] = RETRIEVAL_PIPELINE_VERSION
    model: str
    dimensions: Literal[384] = EMBEDDING_DIMENSIONS
    sources: list[RetrievalSource] = Field(default_factory=list, max_length=20)
    warnings: list[str] = Field(default_factory=list)
    provenance: dict[str, Any] = Field(default_factory=dict)


class RAGSearchResponse(BaseModel):
    status: Literal["succeeded"] = "succeeded"
    pipeline_version: Literal["rag-v2"] = RAG_PIPELINE_VERSION
    model: str
    answer: str
    sources: list[RAGSource] = Field(default_factory=list, max_length=20)
    warnings: list[str] = Field(default_factory=list)
    provenance: dict[str, Any] = Field(default_factory=dict)
