using VniroResearch.UI.ViewModels;
using VniroResearch.UI.Views.Pages;
using Wpf.Ui;
using Wpf.Ui.Abstractions;
using Wpf.Ui.Controls;

namespace VniroResearch.UI;

public partial class MainWindow : FluentWindow
{
    public MainWindowViewModel ViewModel { get; }

    public MainWindow(
        MainWindowViewModel viewModel,
        INavigationService navigationService,
        INavigationViewPageProvider pageProvider,
        ISnackbarService snackbarService)
    {
        ViewModel = viewModel;
        DataContext = this;
        InitializeComponent();

        RootNavigationView.SetPageProviderService(pageProvider);
        navigationService.SetNavigationControl(RootNavigationView);
        snackbarService.SetSnackbarPresenter(SnackbarPresenter);

        Loaded += (_, _) => navigationService.Navigate(typeof(SearchPage));
    }
}
