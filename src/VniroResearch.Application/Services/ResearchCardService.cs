using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Common;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class ResearchCardService(IAppDbContext db, ICurrentUserService currentUser, AuditService audit)
{
    public Task<ResearchCard?> GetByIdAsync(Guid id, CancellationToken ct = default) =>
        db.ResearchCards
            .Include(c => c.WaterBody)
            .Include(c => c.ResearchType)
            .Include(c => c.SamplingDates)
            .Include(c => c.Executors).ThenInclude(e => e.User)
            .Include(c => c.Methods).ThenInclude(m => m.Method)
            .Include(c => c.FishSamples).ThenInclude(s => s.FishSpecies)
            .Include(c => c.FishSamples).ThenInclude(s => s.ParasitologyFindings).ThenInclude(p => p.Parasite)
            .Include(c => c.FishSamples).ThenInclude(s => s.IndicatorMeasurements).ThenInclude(m => m.Indicator)
            .Include(c => c.Attachments)
            .FirstOrDefaultAsync(c => c.Id == id, ct);

    public async Task<IReadOnlyList<ResearchCard>> FindPotentialDuplicatesAsync(
        string title,
        Guid waterBodyId,
        DateOnly? catchStart,
        DateOnly? catchEnd,
        Guid? excludeCardId = null,
        CancellationToken ct = default)
    {
        var normalizedTitle = title.Trim();
        var candidates = await db.ResearchCards
            .Where(c => c.WaterBodyId == waterBodyId
                        && c.CatchDateStart == catchStart
                        && c.CatchDateEnd == catchEnd
                        && (!excludeCardId.HasValue || c.Id != excludeCardId.Value))
            .ToListAsync(ct);

        return candidates
            .Where(c => string.Equals(c.Title.Trim(), normalizedTitle, StringComparison.OrdinalIgnoreCase))
            .ToList();
    }

    public async Task<Result<ResearchCard>> SaveDraftAsync(SaveResearchCardDto dto, CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null)
            return Result<ResearchCard>.Failure("Требуется авторизация.");

        if (string.IsNullOrWhiteSpace(dto.Title))
            return Result<ResearchCard>.Failure("Название исследования обязательно.");

        if (dto.CatchDateStart.HasValue && dto.CatchDateEnd.HasValue && dto.CatchDateEnd < dto.CatchDateStart)
            return Result<ResearchCard>.Failure("Дата окончания вылова не может быть раньше даты начала.");

        if (dto.AnalysisDateStart.HasValue && dto.AnalysisDateEnd.HasValue && dto.AnalysisDateEnd < dto.AnalysisDateStart)
            return Result<ResearchCard>.Failure("Дата окончания анализа не может быть раньше даты начала.");

        ResearchCard card;
        var isNew = !dto.Id.HasValue;

        if (isNew)
        {
            card = new ResearchCard
            {
                Status = ResearchStatus.Draft
            };
            db.ResearchCards.Add(card);
        }
        else
        {
            var existing = await db.ResearchCards
                .Include(c => c.SamplingDates)
                .Include(c => c.Executors)
                .Include(c => c.Methods)
                .Include(c => c.FishSamples).ThenInclude(s => s.ParasitologyFindings)
                .Include(c => c.FishSamples).ThenInclude(s => s.IndicatorMeasurements)
                .FirstOrDefaultAsync(c => c.Id == dto.Id!.Value, ct);

            if (existing is null)
                return Result<ResearchCard>.Failure("Карточка исследования не найдена.");

            if (existing.Status is ResearchStatus.Approved or ResearchStatus.Archived && session.Role != UserRoleCode.Admin)
                return Result<ResearchCard>.Failure("Нельзя редактировать утверждённую или архивную карточку.");

            if (existing.Status == ResearchStatus.InReview && session.Role == UserRoleCode.Researcher)
                return Result<ResearchCard>.Failure("Карточка находится на проверке у заведующего.");

            card = existing;
            card.SamplingDates.Clear();
            card.Executors.Clear();
            card.Methods.Clear();
            card.FishSamples.Clear();
        }

        card.Title = dto.Title.Trim();
        card.ResearchTypeId = dto.ResearchTypeId;
        card.WaterBodyId = dto.WaterBodyId;
        card.FishingGearId = dto.FishingGearId;
        card.CatchPeriodText = dto.CatchPeriodText;
        card.CatchDateStart = dto.CatchDateStart;
        card.CatchDateEnd = dto.CatchDateEnd;
        card.AnalysisDateStart = dto.AnalysisDateStart;
        card.AnalysisDateEnd = dto.AnalysisDateEnd;
        card.ClinicalSummary = dto.ClinicalSummary;
        card.Conclusion = dto.Conclusion;

        foreach (var dt in dto.SamplingDates.Distinct())
            card.SamplingDates.Add(new ResearchSamplingDate { ResearchCardId = card.Id, SamplingDate = dt });

        // Гарантируем наличие автора в участниках карточки
        card.Executors.Add(new ResearchExecutor
        {
            ResearchCardId = card.Id,
            UserId = session.UserId,
            RoleInResearch = ResearchCardRole.Author
        });

        foreach (var execId in dto.ExecutorUserIds.Where(id => id != session.UserId).Distinct())
        {
            card.Executors.Add(new ResearchExecutor
            {
                ResearchCardId = card.Id,
                UserId = execId,
                RoleInResearch = ResearchCardRole.CoExecutor
            });
        }

        foreach (var methodId in dto.MethodIds.Distinct())
            card.Methods.Add(new ResearchCardMethod { ResearchCardId = card.Id, MethodId = methodId });

        foreach (var sDto in dto.FishSamples)
        {
            var sample = new FishSample
            {
                ResearchCardId = card.Id,
                FishSpeciesId = sDto.FishSpeciesId,
                SanitaryStatusId = sDto.SanitaryStatusId,
                FishAge = sDto.FishAge,
                ExaminedCount = sDto.ExaminedCount,
                SampleWeightOrSize = sDto.SampleWeightOrSize,
                ParasitesInMusclesAbsent = sDto.ParasitesInMusclesAbsent
            };

            foreach (var f in sDto.Findings)
            {
                sample.ParasitologyFindings.Add(new ParasitologyFinding
                {
                    FishSampleId = sample.Id,
                    ParasiteId = f.ParasiteId,
                    LocalizationId = f.LocalizationId,
                    InfectedCount = f.InfectedCount,
                    ExtensityPercent = f.ExtensityPercent,
                    IntensityMean = f.IntensityMean,
                    AmplitudeMin = f.AmplitudeMin,
                    AmplitudeMax = f.AmplitudeMax,
                    AbundanceIndex = f.AbundanceIndex,
                    AverageNumber = f.AverageNumber
                });
            }

            foreach (var m in sDto.Measurements)
            {
                sample.IndicatorMeasurements.Add(new IndicatorMeasurement
                {
                    FishSampleId = sample.Id,
                    IndicatorId = m.IndicatorId,
                    ValueQualifier = m.ValueQualifier,
                    NumericValue = m.NumericValue,
                    UncertaintyValue = m.UncertaintyValue,
                    RawDisplayValue = m.RawDisplayValue
                });
            }

            card.FishSamples.Add(sample);
        }

        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(ResearchCard), card.Id, isNew ? AuditActionType.Create : AuditActionType.Update, null, new { card.Title, card.Status }, ct);
        return Result<ResearchCard>.Success(card);
    }

    public async Task<Result<ResearchCard>> SubmitForReviewAsync(Guid cardId, CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null)
            return Result<ResearchCard>.Failure("Требуется авторизация.");

        var card = await db.ResearchCards.FirstOrDefaultAsync(c => c.Id == cardId, ct);
        if (card is null)
            return Result<ResearchCard>.Failure("Карточка не найдена.");

        if (card.Status != ResearchStatus.Draft)
            return Result<ResearchCard>.Failure("Отправить на проверку можно только черновик.");

        var oldStatus = card.Status;
        card.Status = ResearchStatus.InReview;
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(ResearchCard), card.Id, AuditActionType.StatusChange, new { Status = oldStatus }, new { Status = card.Status }, ct);
        return Result<ResearchCard>.Success(card);
    }

    public async Task<Result<ResearchCard>> ApproveAsync(Guid cardId, CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null || session.Role is not (UserRoleCode.HeadOfLab or UserRoleCode.Admin))
            return Result<ResearchCard>.Failure("Утверждать карточки может только заведующий лабораторией или администратор.");

        var card = await db.ResearchCards.Include(c => c.Executors).FirstOrDefaultAsync(c => c.Id == cardId, ct);
        if (card is null)
            return Result<ResearchCard>.Failure("Карточка не найдена.");

        if (card.Status != ResearchStatus.InReview)
            return Result<ResearchCard>.Failure("Утвердить можно только карточку в статусе «На проверке».");

        var oldStatus = card.Status;
        card.Status = ResearchStatus.Approved;
        await EnsureReviewerAddedAsync(card, session.UserId, ct);
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(ResearchCard), card.Id, AuditActionType.StatusChange, new { Status = oldStatus }, new { Status = card.Status }, ct);
        return Result<ResearchCard>.Success(card);
    }

    public async Task<Result<ResearchCard>> ReturnForRevisionAsync(Guid cardId, string comment, CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null || session.Role is not (UserRoleCode.HeadOfLab or UserRoleCode.Admin))
            return Result<ResearchCard>.Failure("Возвращать на доработку может только заведующий лабораторией или администратор.");

        var card = await db.ResearchCards
            .Include(c => c.Executors)
            .Include(c => c.FishSamples).ThenInclude(s => s.ParasitologyFindings)
            .FirstOrDefaultAsync(c => c.Id == cardId, ct);

        if (card is null)
            return Result<ResearchCard>.Failure("Карточка не найдена.");

        if (card.Status != ResearchStatus.InReview)
            return Result<ResearchCard>.Failure("Вернуть на доработку можно только карточку в статусе «На проверке».");

        var oldStatus = card.Status;
        card.Status = ResearchStatus.Draft;
        card.ReviewComment = comment;
        await EnsureReviewerAddedAsync(card, session.UserId, ct);
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(ResearchCard), card.Id, AuditActionType.StatusChange, new { Status = oldStatus }, new { Status = card.Status, Comment = comment }, ct);
        return Result<ResearchCard>.Success(card);
    }

    public async Task<Result> DeleteAsync(Guid cardId, CancellationToken ct = default)
    {
        var session = currentUser.CurrentUser;
        if (session is null)
            return Result.Failure("Требуется авторизация.");

        var card = await db.ResearchCards.FirstOrDefaultAsync(c => c.Id == cardId, ct);
        if (card is null)
            return Result.Failure("Карточка не найдена.");

        card.MarkDeleted();
        await db.SaveChangesAsync(ct);
        await audit.LogAsync(session.UserId, nameof(ResearchCard), card.Id, AuditActionType.Delete, null, null, ct);
        return Result.Success();
    }

    private Task EnsureReviewerAddedAsync(ResearchCard card, Guid reviewerId, CancellationToken ct)
    {
        if (!card.Executors.Any(e => e.UserId == reviewerId && e.RoleInResearch == ResearchCardRole.Reviewer))
        {
            var exec = new ResearchExecutor
            {
                ResearchCardId = card.Id,
                UserId = reviewerId,
                RoleInResearch = ResearchCardRole.Reviewer
            };
            db.ResearchExecutors.Add(exec);
        }
        return Task.CompletedTask;
    }
}
