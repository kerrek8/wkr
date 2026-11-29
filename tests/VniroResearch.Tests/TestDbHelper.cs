using Microsoft.Data.Sqlite;
using Microsoft.EntityFrameworkCore;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;
using VniroResearch.Infrastructure.Persistence;
using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests;

internal static class TestDbHelper
{
    public static AppDbContext CreateSqliteDb(out SqliteConnection connection)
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

    public static async Task<(User Researcher, User Head, User Admin, WaterBody WaterBody, ResearchType ResearchType, Department Department)> SeedMinimalContextAsync(AppDbContext db)
    {
        var hasher = new BcryptPasswordHasher();
        var org = new Organization { Name = "ВНИРО", ShortName = "ВНИРО", Address = "Тюмень" };
        var dept = new Department { OrganizationId = org.Id, Name = "Лаборатория ихтиопатологии" };

        var rResearcher = new Role { Code = UserRoleCode.Researcher, Name = "Исследователь" };
        var rHead = new Role { Code = UserRoleCode.HeadOfLab, Name = "Заведующий" };
        var rAdmin = new Role { Code = UserRoleCode.Admin, Name = "Администратор" };

        var researcher = new User
        {
            DepartmentId = dept.Id,
            RoleId = rResearcher.Id,
            FullName = "Иванов И.И.",
            Position = "Научный сотрудник",
            Login = "researcher",
            PasswordHash = hasher.Hash("pass123")
        };
        var head = new User
        {
            DepartmentId = dept.Id,
            RoleId = rHead.Id,
            FullName = "Петров П.П.",
            Position = "Заведующий лабораторией",
            Login = "head",
            PasswordHash = hasher.Hash("pass123")
        };
        var admin = new User
        {
            DepartmentId = dept.Id,
            RoleId = rAdmin.Id,
            FullName = "Сидоров С.С.",
            Position = "Администратор",
            Login = "admin",
            PasswordHash = hasher.Hash("pass123")
        };

        var basin = new WaterBasin { Name = "Обь-Иртышский" };
        var wb = new WaterBody { BasinId = basin.Id, Name = "р. Иртыш", District = "Тобольский район", ZoneNumber = "13117" };
        var rtype = new ResearchType { Name = "Ихтиопатологическое" };

        db.Organizations.Add(org);
        db.Departments.Add(dept);
        db.Roles.AddRange(rResearcher, rHead, rAdmin);
        db.Users.AddRange(researcher, head, admin);
        db.WaterBasins.Add(basin);
        db.WaterBodies.Add(wb);
        db.ResearchTypes.Add(rtype);
        await db.SaveChangesAsync();

        return (researcher, head, admin, wb, rtype, dept);
    }
}
