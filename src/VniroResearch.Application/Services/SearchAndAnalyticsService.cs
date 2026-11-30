using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.DTOs;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class SearchAndAnalyticsService(IAppDbContext db)
{
    public async Task<List<ResearchSearchItemDto>> SearchAsync(SearchFilterDto filter, CancellationToken ct = default)
    {
        var cards = await BuildFilteredQuery(filter)
            .OrderByDescending(c => c.CatchDateStart)
            .ThenByDescending(c => c.CreatedAtUtc)
            .ToListAsync(ct);

        if (!string.IsNullOrWhiteSpace(filter.QueryText))
        {
            var q = filter.QueryText.Trim();
            cards = cards.Where(c =>
                c.Title.Contains(q, StringComparison.OrdinalIgnoreCase) ||
                (c.ClinicalSummary?.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false) ||
                (c.Conclusion?.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false) ||
                (c.WaterBody?.Name.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false) ||
                (c.WaterBody?.District.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false) ||
                c.FishSamples.Any(s =>
                    (s.FishSpecies?.CommonName.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false) ||
                    s.ParasitologyFindings.Any(p => p.Parasite?.Name.Contains(q, StringComparison.OrdinalIgnoreCase) ?? false)))
                .ToList();
        }

        return cards.Select(c => new ResearchSearchItemDto
        {
            Id = c.Id,
            Title = c.Title,
            WaterBodyName = c.WaterBody?.Name ?? "",
            District = c.WaterBody?.District ?? "",
            CatchPeriod = !string.IsNullOrWhiteSpace(c.CatchPeriodText)
                ? c.CatchPeriodText
                : c.CatchDateStart.HasValue ? $"{c.CatchDateStart:MM.yyyy}" : "",
            FishSpeciesList = string.Join(", ", c.FishSamples.Select(s => s.FishSpecies?.CommonName).Where(n => !string.IsNullOrEmpty(n)).Distinct()),
            ParasitesSummary = string.Join("; ", c.FishSamples.SelectMany(s => s.ParasitologyFindings).Select(p => p.Parasite?.Name).Where(n => !string.IsNullOrEmpty(n)).Distinct()),
            AuthorName = c.Executors.FirstOrDefault(e => e.RoleInResearch == ResearchCardRole.Author)?.User?.FullName ?? "",
            Status = c.Status
        }).ToList();
    }

    public async Task<SummaryStatsDto> GetSummaryStatsAsync(SearchFilterDto filter, CancellationToken ct = default)
    {
        var cards = await BuildFilteredQuery(filter).ToListAsync(ct);

        return new SummaryStatsDto
        {
            TotalCards = cards.Count,
            TotalSamples = cards.Sum(c => c.FishSamples.Count),
            ByStatus = cards.GroupBy(c => c.Status.ToString())
                .Select(g => new SummaryStatItem { Label = g.Key, Count = g.Count() })
                .OrderByDescending(x => x.Count)
                .ToList(),
            ByBasin = cards.GroupBy(c => c.WaterBody?.Basin?.Name ?? "Не указан")
                .Select(g => new SummaryStatItem { Label = g.Key, Count = g.Count() })
                .OrderByDescending(x => x.Count)
                .ToList(),
            TopFishSpecies = cards.SelectMany(c => c.FishSamples)
                .GroupBy(s => s.FishSpecies?.CommonName ?? "Не указан")
                .Select(g => new SummaryStatItem { Label = g.Key, Count = g.Count() })
                .OrderByDescending(x => x.Count)
                .Take(10)
                .ToList()
        };
    }

    private IQueryable<ResearchCard> BuildFilteredQuery(SearchFilterDto filter)
    {
        var query = db.ResearchCards
            .Include(c => c.WaterBody!).ThenInclude(w => w.Basin)
            .Include(c => c.Executors).ThenInclude(e => e.User)
            .Include(c => c.FishSamples).ThenInclude(s => s.FishSpecies)
            .Include(c => c.FishSamples).ThenInclude(s => s.ParasitologyFindings).ThenInclude(p => p.Parasite)
            .AsQueryable();

        if (filter.Status.HasValue)
            query = query.Where(c => c.Status == filter.Status.Value);

        if (filter.DepartmentId.HasValue)
            query = query.Where(c => c.Executors.Any(e => e.User != null && e.User.DepartmentId == filter.DepartmentId.Value));

        if (filter.AuthorUserId.HasValue)
            query = query.Where(c => c.Executors.Any(e => e.UserId == filter.AuthorUserId.Value && e.RoleInResearch == ResearchCardRole.Author));

        if (filter.WaterBodyId.HasValue)
            query = query.Where(c => c.WaterBodyId == filter.WaterBodyId.Value);

        if (filter.WaterBasinId.HasValue)
            query = query.Where(c => c.WaterBody != null && c.WaterBody.BasinId == filter.WaterBasinId.Value);

        if (filter.FishSpeciesId.HasValue)
            query = query.Where(c => c.FishSamples.Any(s => s.FishSpeciesId == filter.FishSpeciesId.Value));

        if (filter.CatchYear.HasValue)
        {
            var yearStr = filter.CatchYear.Value.ToString();
            query = query.Where(c =>
                (c.CatchDateStart.HasValue && c.CatchDateStart.Value.Year == filter.CatchYear.Value) ||
                (c.CatchPeriodText != null && c.CatchPeriodText.Contains(yearStr)));
        }
        else if (!string.IsNullOrWhiteSpace(filter.CatchYearText))
        {
            var yt = filter.CatchYearText.Trim();
            if (int.TryParse(yt, out var exactYear) && yt.Length == 4)
            {
                query = query.Where(c =>
                    (c.CatchDateStart.HasValue && c.CatchDateStart.Value.Year == exactYear) ||
                    (c.CatchPeriodText != null && c.CatchPeriodText.Contains(yt)));
            }
            else
            {
                query = query.Where(c => c.CatchPeriodText != null && c.CatchPeriodText.Contains(yt));
            }
        }

        return query;
    }
}
