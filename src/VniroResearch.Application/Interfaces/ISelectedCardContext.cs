namespace VniroResearch.Application.Interfaces;

public interface ISelectedCardContext
{
    Guid? SelectedCardId { get; set; }
}

public class SelectedCardContext : ISelectedCardContext
{
    public Guid? SelectedCardId { get; set; }
}
