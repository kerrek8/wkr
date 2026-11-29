using VniroResearch.Domain.Entities;
using VniroResearch.Domain.Enums;

namespace VniroResearch.Tests.Domain;

public class BaseEntityTests
{
    [Fact]
    public void NewResearchCard_ShouldHaveNonEmptyGuidAndDraftStatus()
    {
        var card = new ResearchCard { Title = "Тест" };

        Assert.NotEqual(Guid.Empty, card.Id);
        Assert.Equal(ResearchStatus.Draft, card.Status);
        Assert.False(card.IsDeleted);
        Assert.Null(card.DeletedAtUtc);
        Assert.NotNull(card.SamplingDates);
        Assert.NotNull(card.Executors);
        Assert.NotNull(card.Methods);
        Assert.NotNull(card.FishSamples);
        Assert.NotNull(card.Attachments);
    }

    [Fact]
    public void SoftDelete_ShouldSetIsDeletedAndDeletedAtUtc()
    {
        var card = new ResearchCard { Title = "Удаляемая запись" };
        var before = DateTime.UtcNow;

        card.MarkDeleted();

        Assert.True(card.IsDeleted);
        Assert.NotNull(card.DeletedAtUtc);
        Assert.True(card.DeletedAtUtc >= before);
    }
}
