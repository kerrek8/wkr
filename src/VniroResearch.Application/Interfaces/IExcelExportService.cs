using VniroResearch.Application.DTOs;

namespace VniroResearch.Application.Interfaces;

public interface IExcelExportService
{
    Task<byte[]> ExportToXlsxAsync(IEnumerable<ResearchSearchItemDto> items, CancellationToken ct = default);
    Task<byte[]> ExportToCsvAsync(IEnumerable<ResearchSearchItemDto> items, CancellationToken ct = default);
}
