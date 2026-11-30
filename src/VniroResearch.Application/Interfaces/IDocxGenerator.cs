using VniroResearch.Application.DTOs;
using VniroResearch.Domain.Entities;

namespace VniroResearch.Application.Interfaces;

public interface IDocxGenerator
{
    Task<ProtocolDraftDto> BuildProtocolDraftAsync(
        Guid researchCardId,
        string documentNumber,
        CancellationToken ct = default);

    Task<GeneratedDocument> GenerateProtocolFromDraftAsync(
        ProtocolDraftDto draft,
        Guid userId,
        CancellationToken ct = default);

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
