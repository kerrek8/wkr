using System.Text.Encodings.Web;
using System.Text.Json;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class AuditService(IAppDbContext db)
{
    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        WriteIndented = false,
        Encoder = JavaScriptEncoder.UnsafeRelaxedJsonEscaping
    };

    public async Task LogAsync(
        Guid? userId,
        string entityName,
        Guid entityId,
        AuditActionType actionType,
        object? oldValue,
        object? newValue,
        CancellationToken ct = default)
    {
        var log = new AuditLog
        {
            UserId = userId,
            EntityName = entityName,
            EntityId = entityId,
            ActionType = actionType,
            OldValueJson = oldValue is null ? null : JsonSerializer.Serialize(oldValue, JsonOptions),
            NewValueJson = newValue is null ? null : JsonSerializer.Serialize(newValue, JsonOptions),
            TimestampUtc = DateTime.UtcNow
        };

        db.AuditLogs.Add(log);
        await db.SaveChangesAsync(ct);
    }
}
