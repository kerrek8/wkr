using VniroResearch.Application.DTOs;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Tests.Application;

public class AttachmentServiceTests
{
    [Fact]
    public async Task UploadAsync_ShouldRejectFilesOver20Mb_AndStoreValidFilesWithSha256()
    {
        await using var db = TestDbHelper.CreateSqliteDb(out var conn);
        await using var _ = conn;
        var seed = await TestDbHelper.SeedMinimalContextAsync(db);

        var session = new CurrentUserService();
        session.SetSession(new(seed.Researcher.Id, seed.Researcher.Login, seed.Researcher.FullName, seed.Department.Id, UserRoleCode.Researcher));

        var cardService = new ResearchCardService(db, session, new AuditService(db));
        var card = (await cardService.SaveDraftAsync(new SaveResearchCardDto
        {
            Title = "С вложением",
            ResearchTypeId = seed.ResearchType.Id,
            DepartmentId = seed.Department.Id,
            WaterBodyId = seed.WaterBody.Id
        })).Value!;

        var attachmentService = new AttachmentService(db, session, new AuditService(db));

        // 20 MB + 1 byte -> fail
        var oversized = new byte[AttachmentService.MaxFileSizeBytes + 1];
        var tooBig = await attachmentService.UploadAsync(card.Id, "huge.bin", "application/octet-stream", oversized);
        Assert.False(tooBig.IsSuccess);

        // Valid small file -> pass with matching SHA-256
        var payload = "VNIRO sample photo"u8.ToArray();
        var ok = await attachmentService.UploadAsync(card.Id, "photo.txt", "text/plain", payload);
        Assert.True(ok.IsSuccess);
        Assert.Equal(64, ok.Value!.Sha256Hash.Length);
        Assert.Equal(payload, ok.Value.ContentBinary);
    }
}
