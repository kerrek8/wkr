using VniroResearch.Domain.Common;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Domain.Entities;

public class Organization : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public string ShortName { get; set; } = string.Empty;
    public string Address { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;

    public ICollection<Department> Departments { get; set; } = [];
}

public class Department : BaseEntity
{
    public Guid OrganizationId { get; set; }
    public Organization? Organization { get; set; }

    public string Name { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;

    public ICollection<User> Users { get; set; } = [];
}

public class Role : BaseEntity
{
    public UserRoleCode Code { get; set; }
    public string Name { get; set; } = string.Empty;

    public ICollection<User> Users { get; set; } = [];
}

public class User : BaseEntity
{
    public Guid DepartmentId { get; set; }
    public Department? Department { get; set; }

    public Guid RoleId { get; set; }
    public Role? Role { get; set; }

    public string FullName { get; set; } = string.Empty;
    public string Position { get; set; } = string.Empty;
    public string Login { get; set; } = string.Empty;
    public string PasswordHash { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;
}

public class WaterBasin : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;

    public ICollection<WaterBody> WaterBodies { get; set; } = [];
}

public class WaterBody : BaseEntity
{
    public Guid BasinId { get; set; }
    public WaterBasin? Basin { get; set; }

    public string Name { get; set; } = string.Empty;
    public string District { get; set; } = string.Empty;
    public string? ZoneNumber { get; set; }
    public string? SubzoneNumber { get; set; }
    public bool IsActive { get; set; } = true;
}

public class FishSpecies : BaseEntity
{
    public string CommonName { get; set; } = string.Empty;
    public string? LatinName { get; set; }
    public string EcologicalGroup { get; set; } = "Нехищная";
    public bool IsActive { get; set; } = true;
}

public class Parasite : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public string? GroupName { get; set; }
    public bool IsActive { get; set; } = true;
}

public class OrganLocalization : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;
}

public class FishingGear : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;
}

public class ResearchType : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public bool IsActive { get; set; } = true;
}

public class ResearchMethod : BaseEntity
{
    public string Name { get; set; } = string.Empty;
    public string? ReferenceDocument { get; set; }
    public bool IsActive { get; set; } = true;
}

public class IndicatorDefinition : BaseEntity
{
    public string Category { get; set; } = string.Empty;
    public string Code { get; set; } = string.Empty;
    public string Name { get; set; } = string.Empty;
    public string Unit { get; set; } = "мг/кг";
    public decimal? DefaultPdk { get; set; }
    public string? PdkNote { get; set; }
    public bool IsActive { get; set; } = true;
}

public class SanitaryStatus : BaseEntity
{
    public string Name { get; set; } = string.Empty;
}
