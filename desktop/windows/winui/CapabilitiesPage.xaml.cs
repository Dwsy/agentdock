using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Navigation;

namespace AgentDock.ControlPanel;

public sealed partial class CapabilitiesPage : Page
{
    private RuntimeService? _runtime;
    private ControlPanelSettings? _settings;
    private bool _updatingUi;

    public CapabilitiesPage()
    {
        InitializeComponent();
        PageTitle.Text = UiText.Get("Capabilities");
        PageDetail.Text = UiText.Get("CapabilitiesDetail");
        CapabilitiesSectionTitle.Text = UiText.Get("BuiltInCapabilities");
        McpAppsTitle.Text = UiText.Get("McpApps");
        AutomationProperties.SetName(McpAppsModeComboBox, UiText.Get("McpApps"));
        McpAppsFullItem.Content = UiText.Get("Full");
        McpAppsCompactItem.Content = UiText.Get("Compact");
        McpAppsOffItem.Content = UiText.Get("Off");
        SaveButton.Content = UiText.Get("SaveAndRestart");
    }

    protected override async void OnNavigatedTo(NavigationEventArgs e)
    {
        if (e.Parameter is CapabilitiesNavigationRequest request)
        {
            _runtime = request.Runtime;
            ApplySettings(request.Settings);
            return;
        }

        _runtime = e.Parameter as RuntimeService;
        if (_runtime is null) return;
        ApplySettings(await _runtime.GetControlPanelSettingsAsync());
    }

    private void ApplySettings(ControlPanelSettings settings)
    {
        _settings = settings;
        _updatingUi = true;
        McpAppsDetail.Text = UiText.Get("McpAppsDetail");
        SelectComboTag(McpAppsModeComboBox, string.IsNullOrWhiteSpace(settings.McpAppsMode) ? "full" : settings.McpAppsMode);
        _updatingUi = false;
    }

    private static void SelectComboTag(ComboBox combo, string tag)
    {
        foreach (var item in combo.Items.OfType<ComboBoxItem>())
        {
            if (string.Equals(item.Tag?.ToString(), tag, StringComparison.OrdinalIgnoreCase))
            {
                combo.SelectedItem = item;
                return;
            }
        }
        combo.SelectedIndex = 0;
    }

    private async void SaveButton_Click(object sender, RoutedEventArgs e)
    {
        if (_runtime is null || _settings is null) return;
        _settings.McpAppsMode = (McpAppsModeComboBox.SelectedItem as ComboBoxItem)?.Tag?.ToString() ?? "full";
        SaveStatus.Text = UiText.Get("Saving");
        try
        {
            await _runtime.SaveSettingsAsync(_settings);
            await _runtime.RunCoreActionAsync("restart");
            SaveStatus.Text = UiText.Get("Saved");
        }
        catch (Exception ex) { SaveStatus.Text = ex.Message; }
    }
}
