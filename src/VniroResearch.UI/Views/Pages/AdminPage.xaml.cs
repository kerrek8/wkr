using System.Windows.Controls;
using VniroResearch.UI.ViewModels;

namespace VniroResearch.UI.Views.Pages;

public partial class AdminPage : Page
{
    public AdminPage(AdminViewModel viewModel)
    {
        DataContext = viewModel;
        InitializeComponent();
        Loaded += async (_, _) => await viewModel.LoadAsync();
    }
}
