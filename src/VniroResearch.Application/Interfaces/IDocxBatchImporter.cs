using VniroResearch.Application.DTOs;

namespace VniroResearch.Application.Interfaces;

public interface IDocxBatchImporter
{
    Task<ImportBatchPreview> ParseFilesAsync(IEnumerable<string> filePaths, CancellationToken ct = default);
    Task<ImportCommitResult> CommitImportAsync(ImportBatchPreview preview, Guid userId, Guid departmentId, Guid defaultResearchTypeId, CancellationToken ct = default);
}
