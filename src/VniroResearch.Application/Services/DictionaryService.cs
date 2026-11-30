using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Application.Services;

public class DictionaryService(IAppDbContext db, ICurrentUserService? currentUser = null, AuditService? audit = null)
{
    public Task<List<WaterBasin>> GetWaterBasinsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.WaterBasins.Where(b => !activeOnly || b.IsActive).OrderBy(b => b.Name).ToListAsync(ct);

    public Task<List<WaterBody>> GetWaterBodiesAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.WaterBodies.Include(w => w.Basin).Where(w => !activeOnly || w.IsActive).OrderBy(w => w.Name).ToListAsync(ct);

    public Task<List<FishSpecies>> GetFishSpeciesAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.FishSpecies.Where(f => !activeOnly || f.IsActive).OrderBy(f => f.CommonName).ToListAsync(ct);

    public Task<List<Parasite>> GetParasitesAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.Parasites.Where(p => !activeOnly || p.IsActive).OrderBy(p => p.Name).ToListAsync(ct);

    public Task<List<OrganLocalization>> GetLocalizationsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.OrganLocalizations.Where(l => !activeOnly || l.IsActive).OrderBy(l => l.Name).ToListAsync(ct);

    public Task<List<FishingGear>> GetFishingGearsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.FishingGears.Where(g => !activeOnly || g.IsActive).OrderBy(g => g.Name).ToListAsync(ct);

    public Task<List<ResearchType>> GetResearchTypesAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.ResearchTypes.Where(t => !activeOnly || t.IsActive).OrderBy(t => t.Name).ToListAsync(ct);

    public Task<List<ResearchMethod>> GetResearchMethodsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.ResearchMethods.Where(m => !activeOnly || m.IsActive).OrderBy(m => m.Name).ToListAsync(ct);

    public Task<List<IndicatorDefinition>> GetIndicatorsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.IndicatorDefinitions.Where(i => !activeOnly || i.IsActive).OrderBy(i => i.Category).ThenBy(i => i.Name).ToListAsync(ct);

    public Task<List<SanitaryStatus>> GetSanitaryStatusesAsync(CancellationToken ct = default) =>
        db.SanitaryStatuses.OrderBy(s => s.Name).ToListAsync(ct);

    public Task<List<Department>> GetDepartmentsAsync(bool activeOnly = true, CancellationToken ct = default) =>
        db.Departments.Include(d => d.Organization).Where(d => !activeOnly || d.IsActive).OrderBy(d => d.Name).ToListAsync(ct);

    public async Task AddWaterBodyAsync(WaterBody item, CancellationToken ct = default)
    {
        db.WaterBodies.Add(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(WaterBody), item.Id, "Add", item.Name, ct);
    }

    public async Task UpdateWaterBodyAsync(WaterBody item, CancellationToken ct = default)
    {
        db.WaterBodies.Update(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(WaterBody), item.Id, "Update", item.Name, ct);
    }

    public async Task DeleteWaterBodyAsync(WaterBody item, CancellationToken ct = default)
    {
        item.IsActive = false;
        item.MarkDeleted();
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(WaterBody), item.Id, "Delete", item.Name, ct);
    }

    public async Task AddFishSpeciesAsync(FishSpecies item, CancellationToken ct = default)
    {
        db.FishSpecies.Add(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(FishSpecies), item.Id, "Add", item.CommonName, ct);
    }

    public async Task UpdateFishSpeciesAsync(FishSpecies item, CancellationToken ct = default)
    {
        db.FishSpecies.Update(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(FishSpecies), item.Id, "Update", item.CommonName, ct);
    }

    public async Task DeleteFishSpeciesAsync(FishSpecies item, CancellationToken ct = default)
    {
        item.IsActive = false;
        item.MarkDeleted();
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(FishSpecies), item.Id, "Delete", item.CommonName, ct);
    }

    public async Task AddParasiteAsync(Parasite item, CancellationToken ct = default)
    {
        db.Parasites.Add(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(Parasite), item.Id, "Add", item.Name, ct);
    }

    public async Task UpdateParasiteAsync(Parasite item, CancellationToken ct = default)
    {
        db.Parasites.Update(item);
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(Parasite), item.Id, "Update", item.Name, ct);
    }

    public async Task DeleteParasiteAsync(Parasite item, CancellationToken ct = default)
    {
        item.IsActive = false;
        item.MarkDeleted();
        await db.SaveChangesAsync(ct);
        await LogDictAsync(nameof(Parasite), item.Id, "Delete", item.Name, ct);
    }

    private async Task LogDictAsync(string entityName, Guid id, string action, string label, CancellationToken ct)
    {
        if (audit is not null)
        {
            await audit.LogAsync(currentUser?.CurrentUser?.UserId, entityName, id, AuditActionType.DictionaryManage, null,
                new { Action = action, Name = label }, ct);
        }
    }
}
