using System.Security.Cryptography;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Common;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class AttachmentService(IAppDbContext db, ICurrentUserService currentUser, AuditService audit)
{
    public const long MaxFileSizeBytes = 20L * 1024 * 1024;

    public async Task<Result<Attachment>> UploadAsync(
        Guid researchCardId,
        string fileName,
        string contentType,
        byte[] content,
        CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null)
            return Result<Attachment>.Failure("Требуется авторизация.");

        if (string.IsNullOrWhiteSpace(fileName))
            return Result<Attachment>.Failure("Имя файла не может быть пустым.");

        if (content.Length == 0)
            return Result<Attachment>.Failure("Файл пуст.");

        if (content.LongLength > MaxFileSizeBytes)
            return Result<Attachment>.Failure("Размер файла превышает максимально допустимые 20 МБ.");

        var hash = Convert.ToHexStringLower(SHA256.HashData(content));

        var attachment = new Attachment
        {
            ResearchCardId = researchCardId,
            UploadedByUserId = session.UserId,
            FileName = Path.GetFileName(fileName),
            ContentType = string.IsNullOrWhiteSpace(contentType) ? "application/octet-stream" : contentType,
            FileSizeBytes = content.LongLength,
            Sha256Hash = hash,
            ContentBinary = content
        };

        db.Attachments.Add(attachment);
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(Attachment), attachment.Id, AuditActionType.Create, null, new { attachment.FileName, attachment.FileSizeBytes }, ct);

        return Result<Attachment>.Success(attachment);
    }

    public async Task<IReadOnlyList<Attachment>> GetByCardIdAsync(Guid researchCardId, CancellationToken ct = default) =>
        await db.Attachments.Where(a => a.ResearchCardId == researchCardId).ToListAsync(ct);
}
