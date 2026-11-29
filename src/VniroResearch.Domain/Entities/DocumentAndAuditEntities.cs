using VniroResearch.Domain.Common;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Domain.Entities;

public class DocumentTemplate : BaseEntity
{
    public TemplateType TemplateType { get; set; }
    public int VersionNumber { get; set; } = 1;
    public string FileName { get; set; } = string.Empty;
    public byte[] TemplateBinary { get; set; } = [];
    public bool IsActive { get; set; } = true;
}

public class GeneratedDocument : BaseEntity
{
    public Guid? ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }

    public Guid TemplateId { get; set; }
    public DocumentTemplate? Template { get; set; }

    public Guid GeneratedByUserId { get; set; }
    public User? GeneratedByUser { get; set; }

    public string DocumentNumber { get; set; } = string.Empty;
    public DateOnly DocumentDate { get; set; } = DateOnly.FromDateTime(DateTime.UtcNow);
    public byte[] DocumentBinary { get; set; } = [];
}

public class Attachment : BaseEntity
{
    public Guid ResearchCardId { get; set; }
    public ResearchCard? ResearchCard { get; set; }

    public Guid UploadedByUserId { get; set; }
    public User? UploadedByUser { get; set; }

    public string FileName { get; set; } = string.Empty;
    public string ContentType { get; set; } = "application/octet-stream";
    public long FileSizeBytes { get; set; }
    public string Sha256Hash { get; set; } = string.Empty;
    public byte[] ContentBinary { get; set; } = [];
}

public class AuditLog : BaseEntity
{
    public Guid UserId { get; set; }
    public User? User { get; set; }

    public string EntityName { get; set; } = string.Empty;
    public Guid EntityId { get; set; }
    public AuditActionType ActionType { get; set; }
    public string? OldValueJson { get; set; }
    public string? NewValueJson { get; set; }
    public DateTime TimestampUtc { get; set; } = DateTime.UtcNow;
}
