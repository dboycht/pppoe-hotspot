using System;
using System.Collections.Generic;
using System.Drawing;
using System.IO;
using System.Reflection;
using System.Runtime.InteropServices;
using System.Threading.Tasks;
using System.Windows.Forms;

sealed class HotspotForm : Form
{
    static string Version => Assembly.GetExecutingAssembly()
        .GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion ?? "开发构建";

    readonly bool administrator;
    readonly Icon appIcon;
    readonly DesktopPreferences settings = DesktopPreferences.Load();
    readonly DesktopPage overview = new DesktopPage();
    readonly DesktopPage diagnostics = new DesktopPage(fill: true);
    readonly SettingsPage preferences = new SettingsPage();
    readonly DesktopPage about = new DesktopPage();
    readonly Panel content = new Panel { Dock = DockStyle.Fill };
    readonly List<Button> navigation = new List<Button>();
    readonly Label state = DesktopStyle.Text("", 20, true);
    readonly Label context = DesktopStyle.Text();
    readonly Label issue = DesktopStyle.Text();
    readonly Label joinDetails = DesktopStyle.Text();
    readonly Label speed = DesktopStyle.Text();
    readonly Label deviceCount = DesktopStyle.Text();
    readonly ListView devices = new ListView {
        AccessibleName = "当前连接设备", View = View.Details, HeaderStyle = ColumnHeaderStyle.Nonclickable,
        FullRowSelect = true, MultiSelect = false, Dock = DockStyle.Top, Height = 150
    };
    readonly Label diagnosticState = DesktopStyle.Text("尚未采集。");
    readonly Label settingsState = DesktopStyle.Text();
    readonly RichTextBox summary = DesktopStyle.TextArea();
    readonly RichTextBox raw = DesktopStyle.TextArea(true);
    readonly RichTextBox historyText = DesktopStyle.TextArea(true);
    readonly Queue<string> events = new Queue<string>();
    readonly PictureBox qr = new PictureBox {
        Dock = DockStyle.Top, Height = 216, SizeMode = PictureBoxSizeMode.Zoom, AccessibleName = "手机连接二维码"
    };
    static readonly string[] UpstreamIds = { "PPPoE-1", "Wi-Fi", "Ethernet" };
    string SelectedUpstream => upstream.SelectedItem.ToString();
    bool ReviewedUpstream => result.Upstream == UpstreamIds[settings.UpstreamIndex];
    readonly CheckBox showPassword = new CheckBox { Text = "显示热点密码", AutoSize = true };
    readonly Button prepare = DesktopStyle.Button("运行预检");
    readonly Button start = DesktopStyle.Button("启动热点", true);
    readonly Button stop = DesktopStyle.Button("停止热点");
    readonly Button status = DesktopStyle.Button("刷新状态");
    readonly Button collect = DesktopStyle.Button("采集诊断", true);
    readonly Button copyJson = DesktopStyle.Button("复制诊断 JSON");
    readonly Timer refresh = new Timer();
    readonly Timer resizeTimer = new Timer { Interval = 33 };
    bool interactiveResize;
    readonly ComboBox closeBehavior = new ComboBox {
        DropDownStyle = ComboBoxStyle.DropDownList, Width = 165, AccessibleName = "点击关闭按钮时"
    };
    readonly ComboBox upstream = new ComboBox { DropDownStyle = ComboBoxStyle.DropDownList, AccessibleName = "共享的上网连接" };
    readonly NotifyIcon tray = new NotifyIcon();
    readonly ContextMenuStrip trayMenu = new ContextMenuStrip();
    DesktopCard joinCard;
    TableLayoutPanel overviewCards;
    Worker worker;
    WorkerReply result = new WorkerReply { Phase = "idle" };
    string imageData, lastIssue;
    bool busy, diagnosing, exitRequested, closingSession, permitClose, connectionLost, revealed, hasCollected;

    public HotspotForm(bool administrator)
    {
        this.administrator = administrator;
        DoubleBuffered = true;
        resizeTimer.Tick += (_, __) => FlushResize();
        Text = "PPPoE 热点";
        appIcon = System.Drawing.Icon.ExtractAssociatedIcon(Application.ExecutablePath);
        if (appIcon != null) Icon = appIcon;
        Font = new Font("Segoe UI", 10);
        AutoScaleDimensions = new SizeF(96, 96);
        AutoScaleMode = AutoScaleMode.Dpi;
        StartPosition = FormStartPosition.CenterScreen;
        ClientSize = new Size(980, 650);
        MinimumSize = new Size(560, 410);
        BackColor = DesktopStyle.Canvas;
        ForeColor = DesktopStyle.Ink;

        var layout = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2, RowCount = 1 };
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Absolute, 151));
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        var rail = new Panel { Dock = DockStyle.Fill, Margin = new Padding(0), BackColor = DesktopStyle.Rail };
        var menu = new TableLayoutPanel {
            Dock = DockStyle.Top, AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink,
            ColumnCount = 1, Padding = new Padding(12, 20, 12, 12)
        };
        menu.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        var title = DesktopStyle.Text("PPPoE 热点", 13, true);
        title.Margin = new Padding(6, 0, 0, 20);
        menu.Controls.Add(title, 0, menu.RowCount++);
        AddNavigation(menu, "热点", () => SelectPage(overview, 0));
        AddNavigation(menu, "诊断", () => SelectPage(diagnostics, 1));
        AddNavigation(menu, "设置", () => SelectPage(preferences, 2));
        AddNavigation(menu, "关于", () => SelectPage(about, 3));
        rail.Controls.Add(menu);
        layout.Controls.Add(rail, 0, 0);
        layout.Controls.Add(content, 1, 0);
        Controls.Add(layout);

        CreateOverview();
        CreateDiagnostics();
        CreateSettings();
        CreateAbout();
        SelectPage(overview, 0);
        trayMenu.Items.Add("主界面", null, (_, __) => ShowFromTray(overview, 0));
        trayMenu.Items.Add("关于", null, (_, __) => ShowFromTray(about, 3));
        trayMenu.Items.Add("退出", null, (_, __) => {
            exitRequested = true;
            Close();
        });
        tray.ContextMenuStrip = trayMenu;
        tray.Icon = appIcon ?? SystemIcons.Application;
        tray.Text = Text;
        tray.DoubleClick += (_, __) => ShowFromTray(overview, 0);
        tray.Visible = true;

        prepare.Click += async (_, __) => await Execute("prepare");
        start.Click += async (_, __) => {
            if (MessageBox.Show(this, "使用当前 " + SelectedUpstream + " 连接启动热点？Windows 可能会暂时调整网络共享。",
                Text, MessageBoxButtons.YesNo, MessageBoxIcon.Question,
                MessageBoxDefaultButton.Button2) == DialogResult.Yes)
                await Execute("start");
        };
        stop.Click += async (_, __) => await Execute("stop");
        status.Click += async (_, __) => await Execute("status");
        showPassword.CheckedChanged += (_, __) => {
            revealed = showPassword.Checked;
            RenderJoin();
        };
        refresh.Interval = settings.RefreshSeconds * 1000;
        refresh.Tick += async (_, __) => {
            if (!busy && Active) await Execute("snapshot");
        };
        Shown += async (_, __) => {
            FitOverview();
            AddEvent(administrator ? "程序已启动 · 管理员" : "程序已启动 · 只读模式");
            if (settings.PrepareOnLaunch) await Execute("prepare");
        };
        FormClosing += CloseSession;
        Render();
    }

    // Coalesce drag events before DockStyle.Fill propagates the new bounds
    // through the page. Programmatic resizing and maximization stay synchronous.
    protected override void OnResizeBegin(EventArgs e) {
        interactiveResize = true;
        base.OnResizeBegin(e);
    }

    protected override void OnResize(EventArgs e) {
        if (interactiveResize && !resizeTimer.Enabled) {
            SuspendLayout();
            resizeTimer.Start();
        }
        base.OnResize(e);
    }

    protected override void OnResizeEnd(EventArgs e) {
        interactiveResize = false;
        FlushResize();
        base.OnResizeEnd(e);
    }

    void FlushResize() {
        if (!resizeTimer.Enabled) return;
        resizeTimer.Stop();
        ResumeLayout(true);
    }

    bool Running => result.Phase == "running";
    bool Active => Running || result.Phase == "unknown_outcome";

    void AddNavigation(TableLayoutPanel menu, string text, Action select) {
        var button = DesktopStyle.Button(text);
        button.Anchor = AnchorStyles.Left | AnchorStyles.Right;
        button.TextAlign = ContentAlignment.MiddleLeft;
        button.Padding = new Padding(9, 7, 9, 7);
        button.Margin = new Padding(0, 0, 0, 5);
        button.Click += (_, __) => select();
        navigation.Add(button);
        menu.Controls.Add(button, 0, menu.RowCount++);
    }

    void SelectPage(Control page, int selected) {
        content.Controls.Clear();
        content.Controls.Add(page);
        for (int i = 0; i < navigation.Count; i++) {
            var button = navigation[i];
            if (button.FlatStyle != FlatStyle.Flat) continue;
            bool active = i == selected;
            button.BackColor = active ? DesktopStyle.Selected : DesktopStyle.Rail;
            button.FlatAppearance.BorderColor = active ? DesktopStyle.Blue : DesktopStyle.Rail;
        }
        if (page == overview) FitOverview();
    }

    void CreateOverview() {
        overview.AddSection(DesktopStyle.Text("热点", 24, true));
        overviewCards = new TableLayoutPanel {
            AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, Dock = DockStyle.Top, Margin = new Padding(0)
        };
        var control = new DesktopCard();
        control.AddRow(DesktopStyle.Text("共享的上网连接", 10, true));
        upstream.Items.AddRange(new object[] { "宽带拨号 · PPPoE", "Wi-Fi", "有线以太网" });
        upstream.SelectedIndex = settings.UpstreamIndex;
        upstream.SelectedIndexChanged += (_, __) => {
            settings.UpstreamIndex = upstream.SelectedIndex;
            SaveSettings();
            lastIssue = null;
            Render();
        };
        control.AddRow(upstream);
        control.AddRow(state);
        context.ForeColor = DesktopStyle.Muted;
        control.AddRow(context);
        control.AddRow(speed);
        control.AddRow(DesktopStyle.Actions(prepare, start, status, stop));
        issue.ForeColor = DesktopStyle.Muted;
        control.AddRow(issue);
        joinCard = new DesktopCard();
        joinCard.AddRow(DesktopStyle.Text("手机连接", 13, true));
        joinCard.AddRow(qr);
        joinCard.AddRow(joinDetails);
        joinCard.AddRow(showPassword);
        overviewCards.Controls.Add(control, 0, 0);
        overviewCards.Controls.Add(joinCard, 0, 1);
        overview.AddSection(overviewCards);
        overview.ClientSizeChanged += (_, __) => FitOverview();

        var deviceCard = new DesktopCard();
        deviceCard.AddRow(DesktopStyle.Text("当前连接设备", 13, true));
        deviceCard.AddRow(deviceCount);
        devices.Columns.Add("主机名");
        devices.Columns.Add("IP 地址");
        devices.Columns.Add("MAC 地址");
        int lastWidth = -1;
        devices.SizeChanged += (_, __) => {
            int width = Math.Max(0, devices.ClientSize.Width - SystemInformation.VerticalScrollBarWidth);
            if (width == lastWidth) return;
            lastWidth = width;
            int host = width * 25 / 100, mac = width * 32 / 100;
            devices.BeginUpdate();
            try {
                devices.Columns[0].Width = host;
                devices.Columns[2].Width = mac;
                devices.Columns[1].Width = width - host - mac;
            } finally {
                devices.EndUpdate();
            }
        };
        deviceCard.AddRow(devices);
        overview.AddSection(deviceCard);
    }

    void FitOverview() {
        if (overviewCards == null || !overview.IsHandleCreated) return;
        bool sideBySide = overview.ClientSize.Width >= (int)(700 * DeviceDpi / 96.0);
        int columns = sideBySide ? 2 : 1;
        if (overviewCards.ColumnStyles.Count == columns) return;
        overviewCards.SuspendLayout();
        overviewCards.ColumnCount = 2;
        overviewCards.RowCount = 2;
        overviewCards.ColumnStyles.Clear();
        overviewCards.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, sideBySide ? 57 : 100));
        if (sideBySide) overviewCards.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 43));
        overviewCards.SetCellPosition(joinCard, sideBySide ? new TableLayoutPanelCellPosition(1, 0) :
            new TableLayoutPanelCellPosition(0, 1));
        overviewCards.ColumnCount = columns;
        overviewCards.RowCount = sideBySide ? 1 : 2;
        joinCard.Margin = new Padding(sideBySide ? (int)(14 * DeviceDpi / 96.0) : 0, 0, 0, 14);
        overviewCards.ResumeLayout();
    }

    void CreateDiagnostics() {
        diagnostics.AddSection(DesktopStyle.Text("诊断", 24, true));
        var panel = new DesktopCard();
        panel.AddRow(DesktopStyle.Text("网络快照", 13, true));
        panel.AddRow(diagnosticState);
        panel.AddRow(DesktopStyle.Actions(collect, copyJson));
        diagnostics.AddSection(panel);

        var tabs = new TabControl { Dock = DockStyle.Fill, Margin = new Padding(0) };
        AddDiagnosticTab(tabs, "摘要", summary);
        AddDiagnosticTab(tabs, "JSON", raw);
        AddDiagnosticTab(tabs, "操作记录", historyText);
        summary.Text = "采集后可查看 PPPoE、IPv4 / IPv6 默认路由、无线网卡、WinRT 和 ICS。";
        diagnostics.AddSection(tabs, fill: true);

        copyJson.Enabled = false;
        collect.Click += async (_, __) => await CollectDiagnostics();
        copyJson.Click += (_, __) => {
            if (raw.TextLength == 0) return;
            diagnosticState.Text = TryCopy(raw.Text) ? "已复制脱敏诊断 JSON。" : "剪贴板暂不可用，请稍后重试。";
        };
    }

    static void AddDiagnosticTab(TabControl tabs, string title, Control contents) {
        var tab = new TabPage(title) { Padding = new Padding(8), BackColor = DesktopStyle.Card };
        tab.Controls.Add(contents);
        tabs.TabPages.Add(tab);
    }

    void CreateSettings() {
        preferences.AddSection(DesktopStyle.Text("设置", 24, true));
        var inputMargin = new Padding(3, 3, 3, 11);
        var hotspot = new DesktopCard();
        hotspot.AddRow(DesktopStyle.Text("热点频段和密码", 13, true));
        var bands = new[] { "auto", "2.4", "5" };
        var band = new ComboBox {
            DropDownStyle = ComboBoxStyle.DropDownList, AccessibleName = "热点频段", Margin = inputMargin
        };
        band.Items.AddRange(new object[] { "自动", "2.4 GHz", "5 GHz" });
        band.SelectedIndex = Array.IndexOf(bands, settings.Band);
        hotspot.AddRow(band);
        hotspot.AddRow(DesktopStyle.Text("热点密码（留空时，每次启动随机生成）"));
        var password = new TextBox {
            UseSystemPasswordChar = true, Width = 240, AccessibleName = "热点密码", Text = settings.Password,
            Margin = inputMargin
        };
        hotspot.AddRow(password);
        var apply = DesktopStyle.Button("保存热点设置");
        hotspot.AddRow(apply);
        var feedback = DesktopStyle.Text();
        feedback.Visible = false;
        feedback.TextChanged += (_, __) => feedback.Visible = feedback.Text.Length != 0;
        hotspot.AddRow(feedback);
        apply.Click += (_, __) => {
            if (password.Text.Length != 0 && !System.Text.RegularExpressions.Regex.IsMatch(
                password.Text, @"\A[!-~][ -~]{6,61}[!-~]\z")) {
                feedback.Text = "密码需为 8–63 个可打印 ASCII 字符，首尾不能是空格。";
                return;
            }
            settings.Band = bands[band.SelectedIndex];
            settings.Password = password.Text;
            feedback.Text = settings.Save() ? "已保存，下次启动热点时生效。" : "未能保存到此账户，本次运行仍可使用。";
        };
        preferences.AddSection(hotspot);

        var startup = new DesktopCard();
        startup.AddRow(DesktopStyle.Text("启动和刷新", 13, true));
        var keepPrepare = new CheckBox { Text = "打开窗口时自动运行预检", AutoSize = true, Checked = settings.PrepareOnLaunch };
        startup.AddRow(keepPrepare);
        startup.AddRow(DesktopStyle.Text("热点状态更新频率", 10, true));
        var interval = new ComboBox {
            DropDownStyle = ComboBoxStyle.DropDownList, Width = 126, AccessibleName = "热点状态更新频率",
            Margin = inputMargin
        };
        foreach (int seconds in DesktopPreferences.RefreshChoices) interval.Items.Add(seconds + " 秒");
        interval.SelectedIndex = Array.IndexOf(DesktopPreferences.RefreshChoices, settings.RefreshSeconds);
        startup.AddRow(interval);
        startup.AddRow(DesktopStyle.Text("点击关闭按钮时", 10, true));
        closeBehavior.Items.AddRange(new object[] { "每次询问", "缩小至托盘", "退出软件" });
        closeBehavior.SelectedIndex = (int)settings.CloseBehavior;
        closeBehavior.Margin = inputMargin;
        startup.AddRow(closeBehavior);
        settingsState.Visible = settingsState.Text.Length != 0;
        settingsState.TextChanged += (_, __) => settingsState.Visible = settingsState.Text.Length != 0;
        startup.AddRow(settingsState);
        preferences.AddSection(startup);

        var rules = new DesktopCard();
        rules.AddRow(DesktopStyle.Text("权限与会话", 13, true));
        rules.AddRow(DesktopStyle.Text("当前权限    " + (administrator ? "管理员" : "只读")));
        rules.AddRow(DesktopStyle.Text("提权方式    启动时确认 Windows UAC"));
        rules.AddRow(DesktopStyle.Text("预检有效期    3 分钟"));
        rules.AddRow(DesktopStyle.Text("热点会话    启动 10 分钟后尝试自动清理"));
        rules.AddRow(DesktopStyle.Text("启动保护    复核所选上游的默认路由、无线网卡和 ICS 状态"));
        preferences.AddSection(rules);

        keepPrepare.CheckedChanged += (_, __) => {
            settings.PrepareOnLaunch = keepPrepare.Checked;
            SaveSettings();
        };
        interval.SelectedIndexChanged += (_, __) => {
            settings.RefreshSeconds = DesktopPreferences.RefreshChoices[interval.SelectedIndex];
            refresh.Interval = settings.RefreshSeconds * 1000;
            SaveSettings();
        };
        closeBehavior.SelectedIndexChanged += (_, __) => {
            settings.CloseBehavior = (CloseAction)closeBehavior.SelectedIndex;
            SaveSettings();
        };
    }

    void SaveSettings() {
        settingsState.Text = settings.Save() ? "设置已保存。" : "无法保存，本次运行仍使用所选设置。";
    }

    void CreateAbout() {
        about.AddSection(DesktopStyle.Text("关于", 24, true));
        var card = new DesktopCard();
        card.AddRow(DesktopStyle.Text("PPPoE 热点", 16, true));
        card.AddRow(DesktopStyle.Text("版本    " + Version));
        card.AddRow(DesktopStyle.Text("Windows x64 · C# WinForms / .NET Framework 4.8"));
        card.AddRow(DesktopStyle.Text("热点控制    Go / Windows WinRT"));
        card.AddRow(DesktopStyle.Text("源码    github.com/dboycht/pppoe-hotspot"));
        var copy = DesktopStyle.Button("复制源码链接");
        copy.Click += (_, __) => {
            copy.Text = TryCopy("https://github.com/dboycht/pppoe-hotspot") ? "已复制" : "请重试复制";
        };
        card.AddRow(DesktopStyle.Actions(copy));
        about.AddSection(card);
    }

    static bool TryCopy(string text) {
        try {
            Clipboard.SetText(text);
            return true;
        } catch (ExternalException) {
            return false;
        }
    }

    async Task CollectDiagnostics() {
        if (diagnosing || exitRequested) return;
        diagnosing = true;
        collect.Enabled = false;
        diagnosticState.Text = "正在采集只读网络状态…";
        try {
            using (var process = new Worker(diagnostics: true)) {
                WorkerReply reply = await process.Read();
                if (reply.Error != null) throw new IOException(reply.Error);
                summary.Text = DesktopDiagnostic.Parse(reply.DiagnosticJson).Format();
                raw.Text = reply.DiagnosticJson;
                hasCollected = true;
                copyJson.Enabled = true;
                diagnosticState.Text = (administrator ? "管理员" : "普通用户") + "采集 · " + DateTime.Now.ToString("HH:mm:ss");
                AddEvent("网络诊断采集完成");
            }
        } catch (Exception error) when (WorkerError(error) || error is ArgumentException) {
            diagnosticState.Text = "采集失败。";
            if (!hasCollected) summary.Text = error.Message;
            else diagnosticState.Text += "仍显示上次采集结果。 " + error.Message;
            AddEvent("网络诊断采集失败");
        } finally {
            diagnosing = false;
            collect.Enabled = true;
            FinishPendingExit();
        }
    }

    async Task Execute(string command) {
        if (busy || (exitRequested && command != "quit")) return;
        busy = true;
        if (command != "snapshot") Render();
        try {
            if (worker == null) {
                if (command != "prepare") return;
                worker = new Worker();
                result = await worker.Read();
                if (result.Error != null) {
                    lastIssue = result.Error;
                    worker.Dispose();
                    worker = null;
                    AddEvent("控制组件初始化失败");
                    return;
                }
            }
            string oldPhase = result.Phase;
            string request = command;
            if (command == "prepare" && settings.UpstreamIndex == 1) request = "prepare-wifi";
            if (command == "prepare" && settings.UpstreamIndex == 2) request = "prepare-ethernet";
            if (command == "start") request = new StartSettings { Band = settings.Band, Password = settings.Password }.Command();
            result = await worker.Send(request);
            if (command != "snapshot" || result.Error != null) lastIssue = result.Error;
            if (command != "snapshot" || result.Phase != oldPhase)
                AddEvent(OperationName(command) + " · " + PhaseName(result.Phase) +
                    (result.Error == null ? "" : " · 有提示"));
        } catch (Exception error) when (WorkerError(error)) {
            connectionLost = Active || command == "start";
            worker?.Dispose();
            worker = null;
            result = new WorkerReply { Phase = "idle", Error = error.Message };
            lastIssue = error.Message;
            AddEvent("控制组件连接中断");
        } finally {
            busy = false;
            Render();
            if (command != "quit") FinishPendingExit();
        }
    }

    static bool WorkerError(Exception error) => error is IOException || error is InvalidOperationException ||
        error is UnauthorizedAccessException || error is System.ComponentModel.Win32Exception ||
        error is System.Runtime.Serialization.SerializationException;

    void AddEvent(string message) {
        events.Enqueue(DateTime.Now.ToString("HH:mm:ss") + "   " + message);
        if (events.Count > 60) events.Dequeue();
        historyText.Lines = events.ToArray();
        historyText.SelectionStart = historyText.TextLength;
        historyText.ScrollToCaret();
    }

    void ShowFromTray(DesktopPage page, int index) {
        if (exitRequested) return;
        SelectPage(page, index);
        Show();
        if (WindowState == FormWindowState.Minimized) WindowState = FormWindowState.Normal;
        Activate();
    }

    void FinishPendingExit() {
        if (exitRequested && !busy && !diagnosing)
            BeginInvoke(new Action(() => { if (exitRequested && !IsDisposed) Close(); }));
    }

    async void CloseSession(object sender, FormClosingEventArgs eventArgs) {
        if (permitClose || eventArgs.CloseReason == CloseReason.WindowsShutDown ||
            eventArgs.CloseReason == CloseReason.TaskManagerClosing) return;
        if (!exitRequested && eventArgs.CloseReason == CloseReason.UserClosing) {
            var action = settings.CloseBehavior;
            if (action == CloseAction.Ask) {
                using (var prompt = new ClosePrompt(Icon)) {
                    var choice = prompt.ShowDialog(this);
                    if (choice != DialogResult.Yes && choice != DialogResult.No) {
                        eventArgs.Cancel = true;
                        return;
                    }
                    action = choice == DialogResult.Yes ? CloseAction.Tray : CloseAction.Exit;
                    if (prompt.Remember) closeBehavior.SelectedIndex = (int)action;
                }
            }
            if (action == CloseAction.Tray) {
                eventArgs.Cancel = true;
                Hide();
                return;
            }
        }
        if (worker == null && !busy && !diagnosing && !closingSession) return;
        eventArgs.Cancel = true;
        exitRequested = true;
        refresh.Stop();
        if (busy || diagnosing || closingSession) return;
        closingSession = true;
        // Let the first FormClosing event finish before another Close call.
        await Task.Yield();
        await Execute("quit");
        closingSession = false;
        if (result.Phase == "idle" && !connectionLost) {
            permitClose = true;
            Close();
        } else {
            exitRequested = false;
            ShowFromTray(overview, 0);
            Render();
        }
    }

    void Render() {
        state.Text = connectionLost ? "连接已中断" : PhaseName(result.Phase);
        state.ForeColor = Running ? DesktopStyle.Blue : DesktopStyle.Ink;
        context.Text = busy ? "正在读取或更新 Windows 热点状态…" :
            result.Phase == "planned" && ReviewedUpstream ? "已确认 " + SelectedUpstream + " 上游、无线网卡和共享基线。" :
            Running ? "手机扫码加入后，可验证上网。" :
            Active || connectionLost ? "请复核 Windows 移动热点中的会话状态。" :
            "运行预检以检查当前默认路由和 Internet 连接共享。";
        issue.Text = lastIssue != null && lastIssue.Contains("band_unsupported") ? "无线网卡不支持所选热点频段。请在设置中选择自动或其他频段。" : lastIssue ?? (administrator ? "" : "当前为只读模式，启动热点需要管理员权限。");
        issue.Visible = issue.Text.Length != 0;
        prepare.Enabled = !busy && !Active && !connectionLost;
        upstream.Enabled = prepare.Enabled;
        start.Enabled = !busy && administrator && ReviewedUpstream && result.Phase == "planned";
        stop.Enabled = !busy && Running;
        status.Enabled = !busy && Active;
        refresh.Enabled = Active && !exitRequested;
        RenderJoin();
        RenderTelemetry();
    }

    void RenderTelemetry() {
        var rate = Running ? result.Speed : null;
        speed.Text = rate == null
            ? (Running ? "上游上下行速率  暂无数据" : "上游上下行速率  热点启动后显示")
            : "上游总速率  上传 " + FormatSpeed(rate.Upload) + "  下载 " + FormatSpeed(rate.Download);

        var clients = Running ? result.Clients : null;
        deviceCount.Text = clients == null
            ? (Running ? "暂时无法读取设备列表。" : "热点启动后显示已连接的设备。")
            : clients.Length == 0 ? "当前没有设备连接。" : $"已连接 {clients.Length} 台设备";
        var rows = Array.ConvertAll(clients ?? Array.Empty<HotspotClient>(), client => new[] {
            DisplayValue(client.Name), DisplayValue(string.Join(", ", client.Addresses ?? Array.Empty<string>())),
            DisplayValue(client.Mac)
        });
        devices.Visible = rows.Length > 0;
        bool same = rows.Length == devices.Items.Count;
        for (int row = 0; same && row < rows.Length; row++)
            for (int column = 0; same && column < rows[row].Length; column++)
                same = rows[row][column] == devices.Items[row].SubItems[column].Text;
        if (same) return;

        devices.BeginUpdate();
        devices.Items.Clear();
        foreach (var row in rows) devices.Items.Add(new ListViewItem(row));
        devices.EndUpdate();
    }

    static string DisplayValue(string value) => string.IsNullOrWhiteSpace(value) ? "未提供" : value;

    static string FormatSpeed(double bitsPerSecond) {
        if (bitsPerSecond >= 1000000000) return (bitsPerSecond / 1000000000).ToString("0.##") + " Gbps";
        if (bitsPerSecond >= 1000000) return (bitsPerSecond / 1000000).ToString("0.##") + " Mbps";
        if (bitsPerSecond >= 1000) return (bitsPerSecond / 1000).ToString("0.##") + " Kbps";
        return bitsPerSecond.ToString("0") + " bps";
    }

    void RenderJoin() {
        if (!Running && revealed) showPassword.Checked = false;
        showPassword.Visible = Running && !string.IsNullOrEmpty(result.Password);
        joinDetails.Text = Running
            ? "网络名称  " + result.Ssid + (revealed ? "\n热点密码  " + result.Password : "") +
                "\n测试时关闭手机蜂窝数据。"
            : result.Phase == "unknown_outcome" && result.Ssid != null
                ? "待确认的热点  " + result.Ssid
                : "热点启动后显示连接二维码。";
        qr.Visible = Running && result.Qr != null;
        if (imageData == result.Qr) return;
        imageData = result.Qr;
        var previous = qr.Image;
        qr.Image = null;
        previous?.Dispose();
        if (imageData != null)
            using (var bytes = new MemoryStream(Convert.FromBase64String(imageData)))
            using (var bitmap = new Bitmap(bytes))
                qr.Image = new Bitmap(bitmap);
    }

    static string PhaseName(string phase) {
        switch (phase) {
            case "planned": return "预检通过";
            case "running": return "热点已启动";
            case "unknown_outcome": return "热点状态待确认";
            default: return "未启动会话";
        }
    }

    static string OperationName(string command) {
        switch (command) {
            case "prepare": return "运行预检";
            case "start": return "启动热点";
            case "status": return "刷新状态";
            case "stop": return "停止热点";
            case "quit": return "结束会话";
            default: return "会话状态更新";
        }
    }

    protected override void Dispose(bool disposing) {
        if (disposing) {
            tray.Visible = false;
            tray.Dispose();
            trayMenu.Dispose();
            refresh.Dispose();
            resizeTimer.Dispose();
            qr.Image?.Dispose();
            worker?.Dispose();
            // Only the selected page is parented by the window.
            overview.Dispose();
            diagnostics.Dispose();
            preferences.Dispose();
            about.Dispose();
            appIcon?.Dispose();
        }
        base.Dispose(disposing);
    }
}
