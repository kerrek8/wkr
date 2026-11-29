using Microsoft.EntityFrameworkCore;
using VniroResearch.Application.Interfaces;
using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Infrastructure.Persistence;

/// <summary>
/// Идемпотентное начальное заполнение БД тестовыми пользователями и базовыми справочниками ВНИРО.
/// </summary>
public static class SeedData
{
    public static async Task EnsureSeededAsync(AppDbContext db, IPasswordHasher passwordHasher, CancellationToken ct = default)
    {
        if (await db.Roles.AnyAsync(ct))
            return;

        var org = new Organization
        {
            Name = "Тюменский филиал ФГБНУ «ВНИРО» («Госрыбцентр»)",
            ShortName = "ТФ ФГБНУ «ВНИРО»",
            Address = "625023, г. Тюмень, ул. Одесская, 33"
        };
        var dept = new Department
        {
            OrganizationId = org.Id,
            Name = "Лаборатория диагностики и молекулярно-генетического анализа"
        };

        var roleResearcher = new Role { Code = UserRoleCode.Researcher, Name = "Исследователь" };
        var roleHead = new Role { Code = UserRoleCode.HeadOfLab, Name = "Заведующий лабораторией" };
        var roleAdmin = new Role { Code = UserRoleCode.Admin, Name = "Администратор" };

        var users = new[]
        {
            new User
            {
                DepartmentId = dept.Id,
                RoleId = roleAdmin.Id,
                FullName = "Сидоров Сергей Сергеевич",
                Position = "Системный администратор",
                Login = "admin",
                PasswordHash = passwordHasher.Hash("admin123")
            },
            new User
            {
                DepartmentId = dept.Id,
                RoleId = roleHead.Id,
                FullName = "Петров Пётр Петрович",
                Position = "Заведующий лабораторией",
                Login = "head",
                PasswordHash = passwordHasher.Hash("head123")
            },
            new User
            {
                DepartmentId = dept.Id,
                RoleId = roleResearcher.Id,
                FullName = "Иванов Иван Иванович",
                Position = "Научный сотрудник (ихтиопатолог)",
                Login = "researcher",
                PasswordHash = passwordHasher.Hash("researcher123")
            }
        };

        var basin = new WaterBasin { Name = "Обь-Иртышский бассейн" };
        var waterBodies = new[]
        {
            new WaterBody { BasinId = basin.Id, Name = "р. Иртыш", District = "Тобольский район", ZoneNumber = "13117" },
            new WaterBody { BasinId = basin.Id, Name = "оз. Андреевское", District = "Тюменский район" },
            new WaterBody { BasinId = basin.Id, Name = "УНП «Волково»", District = "Тобольский район, д. Полуянова" },
            new WaterBody { BasinId = basin.Id, Name = "р. Тура", District = "г. Тюмень", ZoneNumber = "13117" }
        };

        var fishSpecies = new[]
        {
            new FishSpecies { CommonName = "Тугун", LatinName = "Coregonus tugun", EcologicalGroup = "Нехищная" },
            new FishSpecies { CommonName = "Плотва", LatinName = "Rutilus rutilus", EcologicalGroup = "Нехищная" },
            new FishSpecies { CommonName = "Лещ", LatinName = "Abramis brama", EcologicalGroup = "Нехищная" },
            new FishSpecies { CommonName = "Карась", LatinName = "Carassius carassius", EcologicalGroup = "Нехищная" },
            new FishSpecies { CommonName = "Ряпушка", LatinName = "Coregonus sardinella", EcologicalGroup = "Нехищная" },
            new FishSpecies { CommonName = "Щука", LatinName = "Esox lucius", EcologicalGroup = "Хищная" }
        };

        var parasites = new[]
        {
            new Parasite { Name = "Trichodina sp.", GroupName = "Инфузории" },
            new Parasite { Name = "Proteocephalus sp. (pl)", GroupName = "Цестоды" },
            new Parasite { Name = "Ergasilus sieboldi", GroupName = "Ракообразные" },
            new Parasite { Name = "M. xanthosomus", GroupName = "Трематоды" },
            new Parasite { Name = "T. crassus", GroupName = "Цестоды" }
        };

        var localizations = new[]
        {
            new OrganLocalization { Name = "Мышцы" },
            new OrganLocalization { Name = "Жабры" },
            new OrganLocalization { Name = "Внутренние органы" },
            new OrganLocalization { Name = "Покровы тела" }
        };

        var gears = new[]
        {
            new FishingGear { Name = "Невод" },
            new FishingGear { Name = "Сети" },
            new FishingGear { Name = "Садок" }
        };

        var researchTypes = new[]
        {
            new ResearchType { Name = "Ихтиопатологическое" },
            new ResearchType { Name = "Паразитологическое" },
            new ResearchType { Name = "Комплексное (Приложение А)" }
        };

        var methods = new[]
        {
            new ResearchMethod { Name = "Паразитологический", ReferenceDocument = "Быховская-Павловская, 1985" },
            new ResearchMethod { Name = "Клинический", ReferenceDocument = "Методика ВНИРО" }
        };

        var sanitaryStatuses = new[]
        {
            new SanitaryStatus { Name = "Реализация без ограничений" },
            new SanitaryStatus { Name = "Реализация после промораживания" },
            new SanitaryStatus { Name = "Носительство" }
        };

        var indicators = new[]
        {
            new IndicatorDefinition { Category = "Токсичные элементы", Code = "Pb", Name = "Свинец (Pb)", Unit = "мг/кг", DefaultPdk = 1.0m },
            new IndicatorDefinition { Category = "Токсичные элементы", Code = "Cd", Name = "Кадмий (Cd)", Unit = "мг/кг", DefaultPdk = 0.2m },
            new IndicatorDefinition { Category = "Токсичные элементы", Code = "Hg", Name = "Ртуть (Hg)", Unit = "мг/кг", DefaultPdk = 0.3m, PdkNote = "0,3 — нехищные; 0,6 — хищные" },
            new IndicatorDefinition { Category = "Токсичные элементы", Code = "As", Name = "Мышьяк (As)", Unit = "мг/кг", DefaultPdk = 1.0m, PdkNote = "для пресноводных рыб" },
            new IndicatorDefinition { Category = "Нитрозамины", Code = "NDMA_NDEM", Name = "Нитрозамины (НДМА и НДЭМ)", Unit = "мг/кг", DefaultPdk = 0.003m },
            new IndicatorDefinition { Category = "Пестициды", Code = "HCH", Name = "ГХЦГ (α,β,γ-изомеры)", Unit = "мг/кг", DefaultPdk = 0.03m },
            new IndicatorDefinition { Category = "Пестициды", Code = "DDT", Name = "ДДТ и его метаболиты", Unit = "мг/кг", DefaultPdk = 0.3m },
            new IndicatorDefinition { Category = "Полихлорированные бифенилы", Code = "PCB", Name = "Сумма изомеров ПХБ", Unit = "мг/кг", DefaultPdk = 2.0m },
            new IndicatorDefinition { Category = "Радиологические показатели", Code = "Cs137", Name = "Цезий 137/134", Unit = "Бк/кг", DefaultPdk = 130m },
            new IndicatorDefinition { Category = "Радиологические показатели", Code = "Sr90", Name = "Стронций 90", Unit = "Бк/кг", DefaultPdk = 100m }
        };

        db.Organizations.Add(org);
        db.Departments.Add(dept);
        db.Roles.AddRange(roleResearcher, roleHead, roleAdmin);
        db.Users.AddRange(users);
        db.WaterBasins.Add(basin);
        db.WaterBodies.AddRange(waterBodies);
        db.FishSpecies.AddRange(fishSpecies);
        db.Parasites.AddRange(parasites);
        db.OrganLocalizations.AddRange(localizations);
        db.FishingGears.AddRange(gears);
        db.ResearchTypes.AddRange(researchTypes);
        db.ResearchMethods.AddRange(methods);
        db.SanitaryStatuses.AddRange(sanitaryStatuses);
        db.IndicatorDefinitions.AddRange(indicators);

        await db.SaveChangesAsync(ct);
    }
}
