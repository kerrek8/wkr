using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using VniroResearch.Application.Interfaces;
using VniroResearch.Application.Services;
using VniroResearch.Domain.Enums;
using VniroResearch.UI.Views.Pages;
using Wpf.Ui.Controls;

namespace VniroResearch.UI.ViewModels;

public partial class MainWindowViewModel : ObservableObject
{
    private readonly AuthService _authService;

    [ObservableProperty]
    private string _applicationTitle = "ИС ВНИРО — Учёт научно-исследовательских работ";

    [ObservableProperty]
    private string _currentUserDisplay = string.Empty;

    public ObservableCollection<object> MenuItems { get; } = [];
    public ObservableCollection<object> FooterMenuItems { get; } = [];

    public event Action? LogoutRequested;

    public MainWindowViewModel(ICurrentUserService currentUserService, AuthService authService)
    {
        _authService = authService;
        var user = currentUserService.CurrentUser;
        CurrentUserDisplay = user is null
            ? "Гость"
            : $"{user.FullName} ({user.Role})";

        MenuItems.Add(new NavigationViewItem
        {
            Content = "Поиск и реестр",
            Icon = new SymbolIcon { Symbol = SymbolRegular.Search24 },
            TargetPageType = typeof(SearchPage)
        });
        MenuItems.Add(new NavigationViewItem
        {
            Content = "Карточка НИР",
            Icon = new SymbolIcon { Symbol = SymbolRegular.DocumentAdd24 },
            TargetPageType = typeof(ResearchCardPage)
        });
        MenuItems.Add(new NavigationViewItem
        {
            Content = "Импорт архивов",
            Icon = new SymbolIcon { Symbol = SymbolRegular.ArrowUpload24 },
            TargetPageType = typeof(ImportPage)
        });
        MenuItems.Add(new NavigationViewItem
        {
            Content = "Справочники",
            Icon = new SymbolIcon { Symbol = SymbolRegular.BookDatabase24 },
            TargetPageType = typeof(DictionariesPage)
        });
        MenuItems.Add(new NavigationViewItem
        {
            Content = "Сводки и аналитика",
            Icon = new SymbolIcon { Symbol = SymbolRegular.DataHistogram24 },
            TargetPageType = typeof(AnalyticsPage)
        });

        if (user?.Role == UserRoleCode.Admin)
        {
            FooterMenuItems.Add(new NavigationViewItem
            {
                Content = "Администрирование",
                Icon = new SymbolIcon { Symbol = SymbolRegular.Settings24 },
                TargetPageType = typeof(AdminPage)
            });
        }
    }

    [RelayCommand]
    private async Task LogoutAsync()
    {
        await _authService.LogoutAsync();
        LogoutRequested?.Invoke();
    }
}
