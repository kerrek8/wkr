using System.IO;
using System.Windows;
using Microsoft.EntityFrameworkCore;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.DependencyInjection;
using Microsoft.Extensions.Hosting;
using Serilog;
using VniroResearch.Application;
using VniroResearch.Application.Interfaces;
using VniroResearch.Infrastructure;
using VniroResearch.Infrastructure.Persistence;
using VniroResearch.UI.ViewModels;
using VniroResearch.UI.Views;
using VniroResearch.UI.Views.Pages;
using Wpf.Ui;
using Wpf.Ui.DependencyInjection;

namespace VniroResearch.UI;

public partial class App : System.Windows.Application
{
    private IHost? _host;

    protected override async void OnStartup(StartupEventArgs e)
    {
        base.OnStartup(e);

        var logPath = Path.Combine(AppContext.BaseDirectory, "logs", "vniro-.log");
        Log.Logger = new LoggerConfiguration()
            .MinimumLevel.Information()
            .WriteTo.File(logPath, rollingInterval: RollingInterval.Day)
            .CreateLogger();

        _host = Host.CreateDefaultBuilder()
            .UseSerilog()
            .ConfigureAppConfiguration(cfg =>
            {
                cfg.SetBasePath(AppContext.BaseDirectory);
                cfg.AddJsonFile("appsettings.json", optional: false, reloadOnChange: true);
            })
            .ConfigureServices((context, services) =>
            {
                var connStr = context.Configuration.GetConnectionString("DefaultConnection")
                              ?? throw new InvalidOperationException("Не задана строка подключения DefaultConnection.");

                services.AddApplication();
                services.AddInfrastructure(connStr);

                services.AddNavigationViewPageProvider();
                services.AddSingleton<INavigationService, NavigationService>();
                services.AddSingleton<ISnackbarService, SnackbarService>();

                services.AddTransient<LoginViewModel>();
                services.AddTransient<LoginWindow>();

                services.AddTransient<MainWindowViewModel>();
                services.AddTransient<MainWindow>();

                services.AddTransient<SearchViewModel>();
                services.AddTransient<SearchPage>();

                services.AddTransient<ResearchCardViewModel>();
                services.AddTransient<ResearchCardPage>();

                services.AddTransient<ImportViewModel>();
                services.AddTransient<ImportPage>();

                services.AddTransient<DictionariesViewModel>();
                services.AddTransient<DictionariesPage>();

                services.AddTransient<AnalyticsViewModel>();
                services.AddTransient<AnalyticsPage>();

                services.AddTransient<AdminViewModel>();
                services.AddTransient<AdminPage>();
            })
            .Build();

        await _host.StartAsync();

        var dbInitTask = InitializeDatabaseAsync();
        await RunSessionLoopAsync(dbInitTask);
    }

    private async Task InitializeDatabaseAsync()
    {
        if (_host is null) return;
        try
        {
            using var scope = _host.Services.CreateScope();
            var db = scope.ServiceProvider.GetRequiredService<AppDbContext>();
            var hasher = scope.ServiceProvider.GetRequiredService<IPasswordHasher>();
            await db.Database.MigrateAsync();
            await SeedData.EnsureSeededAsync(db, hasher);
        }
        catch (Exception ex)
        {
            Log.Error(ex, "Ошибка применения миграций PostgreSQL при старте.");
        }
    }

    private async Task RunSessionLoopAsync(Task dbInitTask)
    {
        if (_host is null) return;

        while (true)
        {
            ShutdownMode = ShutdownMode.OnExplicitShutdown;
            var loginWindow = _host.Services.GetRequiredService<LoginWindow>();
            if (loginWindow.DataContext is LoginViewModel loginVm)
                loginVm.AttachDatabaseInitTask(dbInitTask);
            if (loginWindow.ShowDialog() != true)
            {
                Shutdown();
                return;
            }

            var mainWindow = _host.Services.GetRequiredService<MainWindow>();
            var tcs = new TaskCompletionSource();
            mainWindow.Closed += (_, _) => tcs.TrySetResult();
            MainWindow = mainWindow;
            mainWindow.Show();

            await tcs.Task;

            if (!mainWindow.IsLoggingOut)
            {
                Shutdown();
                return;
            }
        }
    }

    protected override async void OnExit(ExitEventArgs e)
    {
        if (_host is not null)
        {
            await _host.StopAsync();
            _host.Dispose();
        }
        Log.CloseAndFlush();
        base.OnExit(e);
    }
}
