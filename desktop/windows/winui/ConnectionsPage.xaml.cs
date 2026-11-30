using System.Diagnostics;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Media;
using Microsoft.UI.Xaml.Navigation;
using Microsoft.UI.Xaml.Shapes;

namespace AgentDock.ControlPanel;

public sealed partial class ConnectionsPage : Page
{
    private const string OfficialEndpoint = NexusEndpoints.Official;
    private const string OfficialDevicesUrl = "https://mcp.nexusdock.co/workspace/devices";

    private RuntimeService? _runtime;
    private NexusConnectionSnapshot? _connection;
    private bool _updatingRemoteService;
    private bool _addingNexus;

    internal event EventHandler? AdvancedSettingsRequested;

    public ConnectionsPage()
    {
        InitializeComponent();

        PageTitle.Text = UiText.Get("Connections");
        PageDetail.Text = UiText.Get("RemoteConnectionPageDetail");
        RemoteSection.Title = UiText.Get("RemoteConnection");
        StatusLabel.Text = UiText.Get("Status");
        RemoteServiceLabel.Text = UiText.Get("RemoteService");
        ChangeRemoteServiceButton.Content = UiText.Get("Change");
        OfficialServiceItem.Content = UiText.Get("OfficialService");
        SelfHostedServiceItem.Content = UiText.Get("SelfHostedService");
        OfficialServiceHint.Text = UiText.Get("OfficialServiceHint");
        SelfHostedEndpointTextBox.Header = UiText.Get("ServiceAddress");
        NexusAliasTextBox.Header = UiText.Get("NexusAliasLabel");
        PairingIntro.Text = UiText.Get("RemotePairingIntro");
        PairingCodeBox.Header = UiText.Get("OneTimePairingCode");
        NexusDevicesLink.Content = UiText.Get("GetPairingCodeFromNexusDock");
        ConnectButton.Content = UiText.Get("Connect");

        AdvancedEntrySection.Title = UiText.Get("AdvancedConnectionSettings");
        AdvancedEntryTitle.Text = UiText.Get("AdvancedConnectionSettings");
        AdvancedEntryDetail.Text = UiText.Get("AdvancedConnectionDetail");
    }

    protected override async void OnNavigatedTo(NavigationEventArgs e)
    {
        if (e.Parameter is ConnectionsNavigationRequest request)
        {
            _runtime = request.Runtime;
            ApplyConnectionState(request.State);
            return;
        }

        _runtime = e.Parameter as RuntimeService;
        if (_runtime is not null) await RefreshAsync();
    }

    private async Task RefreshAsync()
    {
        if (_runtime is null) return;
        ApplyConnectionState(await _runtime.GetNexusConnectionSnapshotAsync());
    }

    private void ApplyConnectionState(NexusConnectionSnapshot state)
    {
        _connection = state;
        _addingNexus = false;

        var servers = LinkedNexusServers(state);
        var connected = servers.Any(server => server.Connected) || state.NexusConnected;
        var paired = servers.Count > 0 || state.Nexus.Paired;

        RemoteState.Text = connected
            ? UiText.Get("Connected")
            : paired ? UiText.Get("NotConnected") : UiText.Get("NotConfigured");
        RemoteStateDot.Fill = new SolidColorBrush(
            connected
                ? Microsoft.UI.Colors.Green
                : paired ? Microsoft.UI.Colors.DarkOrange : Microsoft.UI.Colors.Gray);

        RenderNexusServers(servers);
        SyncRemoteServiceSelection(servers);
        UpdateRemoteServiceEditor();
    }

    /// <summary>让「官方/自建」选择与地址输入框跟随默认那条 Nexus。</summary>
    private void SyncRemoteServiceSelection(IReadOnlyList<NexusServerStatus> servers)
    {
        var endpoint = DefaultNexusEndpoint(servers);
        var official = IsOfficialEndpoint(endpoint);
        _updatingRemoteService = true;
        SelectRemoteService(official ? "official" : "self-hosted");
        SelfHostedEndpointTextBox.Text = official ? "" : endpoint;
        _updatingRemoteService = false;
    }

    /// <summary>
    /// 已链接的 Nexus 列表。运行时没有返回 nexus_list（旧版运行时）时，
    /// 用默认那条单对象兜底，界面仍能看到已配对的服务器。
    /// </summary>
    private static IReadOnlyList<NexusServerStatus> LinkedNexusServers(NexusConnectionSnapshot state)
    {
        if (state.NexusServers.Count > 0)
        {
            return state.NexusServers;
        }

        if (!state.Nexus.Paired)
        {
            return [];
        }

        return
        [
            new NexusServerStatus
            {
                Endpoint = state.Nexus.Endpoint,
                NodeId = state.Nexus.NodeId,
                DeviceId = state.Nexus.DeviceId,
                DeviceTokenStored = state.Nexus.DeviceTokenStored,
                Active = true,
                Connected = state.NexusConnected
            }
        ];
    }

    private static string DefaultNexusEndpoint(IReadOnlyList<NexusServerStatus> servers)
    {
        var active = servers.FirstOrDefault(server => server.Active) ?? servers.FirstOrDefault();
        var endpoint = active?.Endpoint ?? "";
        return string.IsNullOrWhiteSpace(endpoint) ? OfficialEndpoint : endpoint;
    }

    private IReadOnlyList<NexusServerStatus> CurrentServers() =>
        LinkedNexusServers(_connection ?? new NexusConnectionSnapshot(
            new NexusDeviceStatus(false, "", "", "", false),
            false));

    private void RenderNexusServers(IReadOnlyList<NexusServerStatus> servers)
    {
        NexusServerList.Children.Clear();
        var visible = servers.Count > 0;
        NexusServerList.Visibility = visible ? Visibility.Visible : Visibility.Collapsed;
        NexusListDivider.Visibility = visible ? Visibility.Visible : Visibility.Collapsed;
        foreach (var server in servers)
        {
            NexusServerList.Children.Add(BuildNexusServerRow(server));
        }
    }

    private UIElement BuildNexusServerRow(NexusServerStatus server)
    {
        var content = new StackPanel { Spacing = 6 };

        var header = new Grid { ColumnSpacing = 12 };
        header.ColumnDefinitions.Add(new ColumnDefinition { Width = new GridLength(1, GridUnitType.Star) });
        header.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });

        var titles = new StackPanel { Spacing = 2 };
        titles.Children.Add(new TextBlock
        {
            Text = DisplayName(server),
            FontSize = 13,
            FontWeight = Microsoft.UI.Text.FontWeights.SemiBold,
            TextTrimming = TextTrimming.CharacterEllipsis
        });
        titles.Children.Add(new TextBlock
        {
            Text = server.Endpoint,
            FontSize = 11.5,
            Opacity = 0.72,
            TextTrimming = TextTrimming.CharacterEllipsis
        });
        Grid.SetColumn(titles, 0);
        header.Children.Add(titles);

        var badges = new StackPanel
        {
            Orientation = Orientation.Horizontal,
            Spacing = 8,
            VerticalAlignment = VerticalAlignment.Center
        };
        if (server.Active)
        {
            badges.Children.Add(new TextBlock
            {
                Text = UiText.Get("NexusDefaultBadge"),
                FontSize = 11,
                Opacity = 0.72,
                VerticalAlignment = VerticalAlignment.Center
            });
        }
        var dot = new Ellipse { Width = 7, Height = 7, VerticalAlignment = VerticalAlignment.Center };
        dot.Fill = new SolidColorBrush(
            server.Connected ? Microsoft.UI.Colors.Green : Microsoft.UI.Colors.DarkOrange);
        badges.Children.Add(dot);
        badges.Children.Add(new TextBlock
        {
            Text = ConnectionStateText(server),
            FontSize = 11.5,
            VerticalAlignment = VerticalAlignment.Center
        });
        Grid.SetColumn(badges, 1);
        header.Children.Add(badges);
        content.Children.Add(header);

        content.Children.Add(new TextBlock
        {
            Text = NexusDetail(server),
            FontSize = 11,
            Opacity = 0.62,
            TextTrimming = TextTrimming.CharacterEllipsis
        });

        var actions = new StackPanel { Orientation = Orientation.Horizontal, Spacing = 8 };
        // 没有 id 的条目（例如旧版运行时的兜底行）无法定位，隐藏写操作。
        if (!string.IsNullOrWhiteSpace(server.Id))
        {
            if (!server.Active)
            {
                var useButton = new Button
                {
                    Content = UiText.Get("NexusSetDefault"),
                    FontSize = 11.5,
                    Padding = new Thickness(10, 3, 10, 3)
                };
                useButton.Click += async (sender, args) => await UseNexusAsync(server, useButton);
                actions.Children.Add(useButton);
            }

            var unpairButton = new Button
            {
                Content = UiText.Get("NexusUnpair"),
                FontSize = 11.5,
                Padding = new Thickness(10, 3, 10, 3)
            };
            unpairButton.Click += async (sender, args) => await UnpairNexusAsync(server, unpairButton);
            actions.Children.Add(unpairButton);
        }

        if (actions.Children.Count > 0)
        {
            content.Children.Add(actions);
        }

        return content;
    }

    private static string DisplayName(NexusServerStatus server) =>
        string.IsNullOrWhiteSpace(server.Alias) ? server.Endpoint : server.Alias;

    /// <summary>
    /// 连接状态：已连接 / 离线（设备凭据不在本机，必然连不上）/ 未连接（凭据在位但未握手）。
    /// </summary>
    private static string ConnectionStateText(NexusServerStatus server)
    {
        if (server.Connected) return UiText.Get("Connected");
        if (!server.DeviceTokenStored) return UiText.Get("NexusOffline");
        return UiText.Get("NotConnected");
    }

    private static string NexusDetail(NexusServerStatus server)
    {
        var parts = new List<string>();
        if (!string.IsNullOrWhiteSpace(server.NodeId))
        {
            parts.Add(server.NodeId);
        }

        var version = string.IsNullOrWhiteSpace(server.ServerVersion)
            ? server.ServerEdition
            : server.ServerVersion;
        if (!string.IsNullOrWhiteSpace(version))
        {
            parts.Add(UiText.Format("NexusServerVersion", version));
        }

        return string.Join(" · ", parts);
    }

    private async Task UseNexusAsync(NexusServerStatus server, Button button)
    {
        if (_runtime is null || string.IsNullOrWhiteSpace(server.Id)) return;

        button.IsEnabled = false;
        try
        {
            var result = await _runtime.UseNexusAsync(server.Id);
            ApplyNexusMutation(result);
            ConnectionActionStatus.Text = UiText.Get("NexusDefaultApplied");
        }
        catch (Exception ex)
        {
            ConnectionActionStatus.Text = ex.Message;
        }
        finally
        {
            button.IsEnabled = true;
        }
    }

    private async Task UnpairNexusAsync(NexusServerStatus server, Button button)
    {
        if (_runtime is null || string.IsNullOrWhiteSpace(server.Id)) return;
        if (!await ConfirmUnpairAsync(server)) return;

        button.IsEnabled = false;
        try
        {
            var result = await _runtime.UnpairNexusAsync(server.Id);
            ApplyNexusMutation(result);
            ConnectionActionStatus.Text = UiText.Get("NexusUnpairCompleted");
        }
        catch (Exception ex)
        {
            ConnectionActionStatus.Text = ex.Message;
        }
        finally
        {
            button.IsEnabled = true;
        }
    }

    private async Task<bool> ConfirmUnpairAsync(NexusServerStatus server)
    {
        var dialog = new ContentDialog
        {
            XamlRoot = XamlRoot,
            Title = UiText.Get("NexusUnpairConfirmTitle"),
            Content = UiText.Format("NexusUnpairConfirmMessage", DisplayName(server)),
            PrimaryButtonText = UiText.Get("NexusUnpair"),
            CloseButtonText = UiText.Get("Cancel"),
            DefaultButton = ContentButton.Close
        };
        return await dialog.ShowAsync() == ContentDialogResult.Primary;
    }

    /// <summary>
    /// 写接口已经带回最新列表与默认项，直接用回包刷新界面，
    /// 不再额外拉一次状态。
    /// </summary>
    private void ApplyNexusMutation(NexusMutationResult result)
    {
        var servers = result.NexusServers;
        if (!string.IsNullOrWhiteSpace(result.ActiveNexusId))
        {
            foreach (var server in servers)
            {
                server.Active = string.Equals(server.Id, result.ActiveNexusId, StringComparison.OrdinalIgnoreCase);
            }
        }

        var active = servers.FirstOrDefault(server => server.Active) ?? servers.FirstOrDefault();
        var device = active is null
            ? new NexusDeviceStatus(false, "", "", "", false)
            : new NexusDeviceStatus(
                true,
                active.Endpoint,
                active.NodeId,
                active.DeviceId,
                active.DeviceTokenStored);

        _connection = new NexusConnectionSnapshot(device, servers.Any(server => server.Connected))
        {
            NexusServers = servers,
            ActiveNexusId = string.IsNullOrWhiteSpace(result.ActiveNexusId)
                ? active?.Id ?? ""
                : result.ActiveNexusId
        };

        RenderNexusServers(servers);
        SyncRemoteServiceSelection(servers);
        UpdateRemoteServiceEditor();
    }

    private void ChangeRemoteServiceButton_Click(object sender, RoutedEventArgs e)
    {
        _addingNexus = !_addingNexus;
        UpdateRemoteServiceEditor();
    }

    private void RemoteServiceComboBox_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_updatingRemoteService) return;
        UpdateRemoteServiceEditor();
    }

    private void SelfHostedEndpointTextBox_TextChanged(object sender, TextChangedEventArgs e)
    {
        if (_updatingRemoteService) return;
        UpdateRemoteServiceValue();
    }

    private void UpdateRemoteServiceEditor()
    {
        var selfHosted = SelectedRemoteService() == "self-hosted";
        SelfHostedEndpointTextBox.Visibility = selfHosted ? Visibility.Visible : Visibility.Collapsed;
        OfficialServiceHint.Visibility = selfHosted ? Visibility.Collapsed : Visibility.Visible;
        UpdatePairingControls();
        UpdateRemoteServiceValue();
    }

    private void UpdatePairingControls()
    {
        var servers = CurrentServers();
        var hasServers = servers.Count > 0;
        // 已链接过 Nexus 时默认收起配对表单，需要时用「添加」再展开。
        var showForm = _addingNexus || !hasServers;

        PairingForm.Visibility = showForm ? Visibility.Visible : Visibility.Collapsed;
        ConnectButton.Visibility = showForm ? Visibility.Visible : Visibility.Collapsed;
        RemoteServiceEditor.Visibility = _addingNexus ? Visibility.Visible : Visibility.Collapsed;
        NexusDevicesLink.Visibility = showForm && SelectedRemoteService() == "official"
            ? Visibility.Visible
            : Visibility.Collapsed;
        NexusDevicesLink.Content = hasServers && IsOfficialEndpoint(DefaultNexusEndpoint(servers))
            ? UiText.Get("ManageConnectedDevices")
            : UiText.Get("GetPairingCodeFromNexusDock");

        ConnectButton.Content = hasServers ? UiText.Get("Pair") : UiText.Get("Connect");
        ChangeRemoteServiceButton.Content = _addingNexus
            ? UiText.Get("Done")
            : hasServers ? UiText.Get("Add") : UiText.Get("Change");
    }

    private void UpdateRemoteServiceValue()
    {
        var servers = CurrentServers();
        if (!_addingNexus && servers.Count > 0)
        {
            // 多条 Nexus 时「远程服务」指的是默认那条。
            var endpoint = DefaultNexusEndpoint(servers);
            RemoteServiceValue.Text = IsOfficialEndpoint(endpoint)
                ? UiText.Get("OfficialService") + " · nexusdock.co"
                : UiText.Get("SelfHostedService") + " · " + endpoint;
            return;
        }

        if (SelectedRemoteService() != "self-hosted")
        {
            RemoteServiceValue.Text = UiText.Get("OfficialService") + " · nexusdock.co";
            return;
        }

        var endpoint2 = SelfHostedEndpointTextBox.Text.Trim();
        RemoteServiceValue.Text = string.IsNullOrWhiteSpace(endpoint2)
            ? UiText.Get("SelfHostedService")
            : UiText.Get("SelfHostedService") + " · " + endpoint2;
    }

    private void SelectRemoteService(string service)
    {
        foreach (var item in RemoteServiceComboBox.Items.OfType<ComboBoxItem>())
        {
            if (!string.Equals(item.Tag?.ToString(), service, StringComparison.OrdinalIgnoreCase)) continue;
            RemoteServiceComboBox.SelectedItem = item;
            return;
        }
        RemoteServiceComboBox.SelectedItem = OfficialServiceItem;
    }

    private string SelectedRemoteService() =>
        (RemoteServiceComboBox.SelectedItem as ComboBoxItem)?.Tag?.ToString() ?? "official";

    private string SelectedEndpoint() =>
        SelectedRemoteService() == "self-hosted"
            ? SelfHostedEndpointTextBox.Text.Trim()
            : OfficialEndpoint;

    private async void ConnectButton_Click(object sender, RoutedEventArgs e)
    {
        if (_runtime is null || sender is not Button button) return;

        var endpoint = SelectedEndpoint();
        if (string.IsNullOrWhiteSpace(endpoint))
        {
            ConnectionActionStatus.Text = UiText.Get("ServiceAddressRequired");
            return;
        }

        if (string.IsNullOrWhiteSpace(PairingCodeBox.Password)) return;

        button.IsEnabled = false;
        ConnectionActionStatus.Text = UiText.Get("Pairing");
        try
        {
            var result = await _runtime.PairNexusAsync(endpoint, PairingCodeBox.Password, NexusAliasTextBox.Text);
            PairingCodeBox.Password = "";
            NexusAliasTextBox.Text = "";
            _addingNexus = false;
            ApplyNexusMutation(result);
            ConnectionActionStatus.Text = UiText.Get("PairingCompleted");
        }
        catch (Exception ex)
        {
            ConnectionActionStatus.Text = ex.Message;
        }
        finally
        {
            button.IsEnabled = true;
        }
    }

    private void AdvancedSettingsButton_Click(object sender, RoutedEventArgs e) =>
        AdvancedSettingsRequested?.Invoke(this, EventArgs.Empty);

    private void NexusDevicesLink_Click(object sender, RoutedEventArgs e) =>
        Process.Start(new ProcessStartInfo(OfficialDevicesUrl) { UseShellExecute = true });

    private static bool IsOfficialEndpoint(string endpoint) =>
        string.Equals(endpoint.Trim().TrimEnd('/'), OfficialEndpoint, StringComparison.OrdinalIgnoreCase);
}
