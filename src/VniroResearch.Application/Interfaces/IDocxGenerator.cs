using VniroResearch.Domain.Entities;

namespace VniroResearch.Application.Interfaces;

public interface IDocxGenerator
{
    Task<GeneratedDocument> GenerateProtocolAsync(
        Guid researchCardId,
        Guid userId,
        string documentNumber,
        CancellationToken ct = default);

    Task<byte[]> GenerateAppendixABytesAsync(
        IEnumerable<ResearchCard> cards,
        string periodTitle,
        CancellationToken ct = default);
}
