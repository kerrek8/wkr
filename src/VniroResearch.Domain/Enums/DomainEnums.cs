namespace VniroResearch.Domain.Enums;

public enum ResearchStatus
{
    Draft = 0,
    InReview = 1,
    Approved = 2,
    Archived = 3
}

public enum UserRoleCode
{
    Researcher = 0,
    HeadOfLab = 1,
    Admin = 2
}

public enum ResearchCardRole
{
    Author = 0,
    CoExecutor = 1,
    Reviewer = 2
}

public enum ValueQualifier
{
    Exact = 0,
    LessThan = 1,
    NoData = 2
}

public enum TemplateType
{
    Protocol = 0,
    AppendixA = 1
}

public enum AuditActionType
{
    Create = 0,
    Update = 1,
    StatusChange = 2,
    Delete = 3,
    Import = 4,
    Login = 5,
    Logout = 6,
    Export = 7,
    UserManage = 8,
    DictionaryManage = 9
}
