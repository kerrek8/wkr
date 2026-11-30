using Microsoft.Data.Sqlite;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Persistence;

namespace VniroResearch.Tests.Infrastructure;

public class DbContext4NfTests
{
    private static AppDbContext CreateInMemoryContext(out SqliteConnection connection)
    {
        connection = new SqliteConnection("DataSource=:memory:");
        connection.Open();

        var options = new DbContextOptionsBuilder<AppDbContext>()
            .UseSqlite(connection)
            .Options;

        var db = new AppDbContext(options);
        db.Database.EnsureCreated();
        return db;
    }

    [Fact]
    public async Task SoftDeletedCard_ShouldBeExcludedFromDefaultQueries()
    {
        await using var db = CreateInMemoryContext(out var conn);
        await using var _ = conn;

        var org = new Organization { Name = "ВНИРО", ShortName = "ВНИРО", Address = "Тюмень" };
        var dept = new Department { OrganizationId = org.Id, Name = "Лаборатория" };
        var role = new Role { Name = "Исследователь" };
        var user = new User { DepartmentId = dept.Id, RoleId = role.Id, FullName = "Иванов И.И.", Login = "ivanov", PasswordHash = "hash" };
        var basin = new WaterBasin { Name = "Обь-Иртышский" };
        var wb = new WaterBody { BasinId = basin.Id, Name = "р. Иртыш", District = "Тобольский" };
        var rtype = new ResearchType { Name = "Ихтиопатологическое" };

        db.Organizations.Add(org);
        db.Departments.Add(dept);
        db.Roles.Add(role);
        db.Users.Add(user);
        db.WaterBasins.Add(basin);
        db.WaterBodies.Add(wb);
        db.ResearchTypes.Add(rtype);

        var card = new ResearchCard
        {
            Title = "Исследование 1",
            ResearchTypeId = rtype.Id,
            WaterBodyId = wb.Id
        };
        card.Executors.Add(new ResearchExecutor { ResearchCardId = card.Id, UserId = user.Id, RoleInResearch = ResearchCardRole.Author });
        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        card.MarkDeleted();
        await db.SaveChangesAsync();

        var visibleCards = await db.ResearchCards.ToListAsync();
        Assert.Empty(visibleCards);

        var allCards = await db.ResearchCards.IgnoreQueryFilters().ToListAsync();
        Assert.Single(allCards);
        Assert.True(allCards[0].IsDeleted);
        Assert.NotNull(allCards[0].DeletedAtUtc);
    }

    [Fact]
    public async Task CompositeKeys_For4NfJoinTables_ShouldPersistCleanly()
    {
        await using var db = CreateInMemoryContext(out var conn);
        await using var _ = conn;

        var org = new Organization { Name = "ВНИРО" };
        var dept = new Department { OrganizationId = org.Id, Name = "Лаб" };
        var role = new Role { Name = "Исследователь" };
        var user = new User { DepartmentId = dept.Id, RoleId = role.Id, FullName = "Петров П.П.", Login = "petrov", PasswordHash = "h" };
        var basin = new WaterBasin { Name = "Бассейн" };
        var wb = new WaterBody { BasinId = basin.Id, Name = "оз. Андреевское", District = "Тюменский" };
        var rtype = new ResearchType { Name = "Паразитологическое" };
        var method = new ResearchMethod { Name = "Паразитологический" };

        db.Organizations.Add(org);
        db.Departments.Add(dept);
        db.Roles.Add(role);
        db.Users.Add(user);
        db.WaterBasins.Add(basin);
        db.WaterBodies.Add(wb);
        db.ResearchTypes.Add(rtype);
        db.ResearchMethods.Add(method);

        var card = new ResearchCard
        {
            Title = "Карточка 4НФ",
            ResearchTypeId = rtype.Id,
            WaterBodyId = wb.Id
        };
        card.SamplingDates.Add(new ResearchSamplingDate { ResearchCardId = card.Id, SamplingDate = new DateOnly(2022, 5, 17) });
        card.SamplingDates.Add(new ResearchSamplingDate { ResearchCardId = card.Id, SamplingDate = new DateOnly(2022, 5, 18) });
        card.Executors.Add(new ResearchExecutor { ResearchCardId = card.Id, UserId = user.Id, RoleInResearch = ResearchCardRole.Author });
        card.Methods.Add(new ResearchCardMethod { ResearchCardId = card.Id, MethodId = method.Id });

        db.ResearchCards.Add(card);
        await db.SaveChangesAsync();

        var loaded = await db.ResearchCards
            .Include(c => c.SamplingDates)
            .Include(c => c.Executors)
            .Include(c => c.Methods)
            .SingleAsync();

        Assert.Equal(2, loaded.SamplingDates.Count);
        Assert.Single(loaded.Executors);
        Assert.Single(loaded.Methods);
    }
}
