using System;
using System.Drawing;
using System.IO;
using System.Threading.Tasks;
using System.Windows.Forms;

sealed class HotspotForm : Form
{
    static readonly Color Ink = Color.FromArgb(19, 36, 51);
    static readonly Color Muted = Color.FromArgb(74, 95, 112);
    static readonly Color Accent = Color.FromArgb(0, 105, 100);

    readonly bool administrator;
    readonly Label state = TextLabel(22, true);
    readonly Label context = TextLabel(10);
    readonly Label details = TextLabel(10);
    readonly Label joinTitle = TextLabel(13, true);
    readonly Label joinDetails = TextLabel(10);
    readonly PictureBox qr = new PictureBox { Width = 220, Height = 220, SizeMode = PictureBoxSizeMode.Zoom };
    readonly Button prepare = ActionButton("运行预检");
    readonly Button start = ActionButton("启动热点");
    readonly Button stop = ActionButton("停止热点");
    readonly Button status = ActionButton("刷新状态");
    readonly Timer refresh = new Timer { Interval = 2500 };
    Worker worker;
    WorkerReply result = new WorkerReply { Phase = "idle" };
    string imageData;
    bool busy, permitClose, connectionLost;

    public HotspotForm(bool administrator)
    {
        this.administrator = administrator;
        Text = "PPPoE 热点";
        Font = new Font("Microsoft YaHei UI", 10);
        AutoScaleMode = AutoScaleMode.Dpi;
        StartPosition = FormStartPosition.CenterScreen;
        ClientSize = new Size(780, 460);
        MinimumSize = new Size(720, 485);
        BackColor = Color.FromArgb(239, 245, 247);
        ForeColor = Ink;

        var layout = new TableLayoutPanel { Dock = DockStyle.Fill, Padding = new Padding(22), ColumnCount = 2, RowCount = 2 };
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 60));
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 40));
        layout.RowStyles.Add(new RowStyle(SizeType.Absolute, 67));
        layout.RowStyles.Add(new RowStyle(SizeType.Percent, 100));
        Controls.Add(layout);

        var header = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2 };
        header.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 65));
        header.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 35));
        var title = TextLabel(23, true);
        title.Text = "PPPoE 热点";
        title.TextAlign = ContentAlignment.MiddleLeft;
        var permission = TextLabel(10);
        permission.Text = administrator ? "管理员权限" : "只读模式";
        permission.TextAlign = ContentAlignment.MiddleRight;
        permission.ForeColor = Accent;
        header.Controls.Add(title, 0, 0);
        header.Controls.Add(permission, 1, 0);
        layout.Controls.Add(header, 0, 0);
        layout.SetColumnSpan(header, 2);

        var left = Card();
        left.Margin = new Padding(0, 0, 8, 0);
        left.RowStyles.Add(new RowStyle(SizeType.Absolute, 28));
        left.RowStyles.Add(new RowStyle(SizeType.Absolute, 57));
        left.RowStyles.Add(new RowStyle(SizeType.Absolute, 49));
        left.RowStyles.Add(new RowStyle(SizeType.Absolute, 85));
        left.RowStyles.Add(new RowStyle(SizeType.Percent, 100));
        var upstream = TextLabel(10, true);
        upstream.Text = "宽带拨号 · PPPoE";
        upstream.ForeColor = Accent;
        left.Controls.Add(upstream, 0, 0);
        left.Controls.Add(state, 0, 1);
        context.ForeColor = Muted;
        left.Controls.Add(context, 0, 2);
        var actions = new TableLayoutPanel { Dock = DockStyle.Fill, ColumnCount = 2, RowCount = 2 };
        actions.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 50));
        actions.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 50));
        actions.RowStyles.Add(new RowStyle(SizeType.Percent, 50));
        actions.RowStyles.Add(new RowStyle(SizeType.Percent, 50));
        actions.Controls.Add(prepare, 0, 0);
        actions.Controls.Add(start, 1, 0);
        actions.Controls.Add(status, 0, 1);
        actions.Controls.Add(stop, 1, 1);
        start.BackColor = Accent;
        start.ForeColor = Color.White;
        left.Controls.Add(actions, 0, 3);
        details.ForeColor = Muted;
        left.Controls.Add(details, 0, 4);
        layout.Controls.Add(left, 0, 1);

        var right = Card();
        right.Margin = new Padding(8, 0, 0, 0);
        right.RowStyles.Add(new RowStyle(SizeType.Absolute, 38));
        right.RowStyles.Add(new RowStyle(SizeType.Percent, 100));
        right.RowStyles.Add(new RowStyle(SizeType.Absolute, 68));
        joinTitle.Text = "手机连接";
        right.Controls.Add(joinTitle, 0, 0);
        qr.Dock = DockStyle.Fill;
        qr.Margin = new Padding(3, 0, 3, 0);
        right.Controls.Add(qr, 0, 1);
        joinDetails.ForeColor = Muted;
        joinDetails.TextAlign = ContentAlignment.MiddleCenter;
        right.Controls.Add(joinDetails, 0, 2);
        layout.Controls.Add(right, 1, 1);

        prepare.Click += async (_, __) => await Execute("prepare");
        start.Click += async (_, __) => {
            if (MessageBox.Show("使用当前 PPPoE 连接启动临时热点？Windows 可能会暂时调整网络共享。",
                Text, MessageBoxButtons.YesNo, MessageBoxIcon.Question,
                MessageBoxDefaultButton.Button2) == DialogResult.Yes)
                await Execute("start");
        };
        stop.Click += async (_, __) => await Execute("stop");
        status.Click += async (_, __) => await Execute("status");
        refresh.Tick += async (_, __) => {
            if (!busy && Active) await Execute("snapshot");
        };
        Shown += async (_, __) => await Execute("prepare");
        FormClosing += CloseSession;
        Render();
    }

    bool Active => result.Phase == "running" || result.Phase == "unknown_outcome";

    async Task Execute(string command)
    {
        if (busy) return;
        busy = true;
        if (command != "snapshot") Render();
        try {
            if (worker == null) {
                if (command != "prepare") return;
                worker = new Worker();
                result = await worker.Read();
                if (result.Error != null) {
                    worker.Dispose();
                    worker = null;
                    return;
                }
            }
            result = await worker.Send(command);
        } catch (Exception error) when (error is IOException || error is InvalidOperationException ||
            error is UnauthorizedAccessException || error is System.ComponentModel.Win32Exception ||
            error is System.Runtime.Serialization.SerializationException) {
            connectionLost = Active || command == "start";
            worker?.Dispose();
            worker = null;
            result = new WorkerReply { Phase = "idle", Error = error.Message };
        } finally {
            busy = false;
            Render();
        }
    }

    async void CloseSession(object sender, FormClosingEventArgs eventArgs)
    {
        if (permitClose || worker == null && !busy) return;
        eventArgs.Cancel = true;
        if (busy) return;
        await Execute("quit");
        if (result.Phase == "idle" && !connectionLost) {
            permitClose = true;
            Close();
        }
    }

    void Render()
    {
        switch (result.Phase) {
            case "planned": state.Text = "预检通过"; break;
            case "running": state.Text = "热点已启动"; break;
            case "unknown_outcome": state.Text = "热点状态待确认"; break;
            default: state.Text = connectionLost ? "连接已中断" : "未启动会话"; break;
        }
        context.Text = busy ? "正在读取或更新 Windows 热点状态…" :
            result.Phase == "planned" ? "已确认 PPPoE 上游、无线网卡和共享基线。" :
            result.Phase == "running" ? "关闭手机蜂窝数据后扫码连接。" :
            result.Phase == "unknown_outcome" || connectionLost ? "请复核 Windows 移动热点中的会话状态。" :
            "预检会检查 PPPoE 默认路由和 Internet 连接共享。";
        details.Text = result.Error ?? (administrator ? "" : "需要管理员权限才能启动热点。");
        prepare.Enabled = !busy && !Active && !connectionLost;
        start.Enabled = !busy && administrator && result.Phase == "planned";
        stop.Enabled = !busy && result.Phase == "running";
        status.Enabled = !busy && Active;
        refresh.Enabled = Active;
        joinDetails.Text = result.Phase == "running"
            ? "名称  " + result.Ssid + "\n密码  " + result.Password
            : result.Phase == "unknown_outcome" && result.Ssid != null
                ? "待确认的热点  " + result.Ssid
                : "热点启动后显示连接二维码。";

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

    protected override void Dispose(bool disposing)
    {
        if (disposing) {
            refresh.Dispose();
            qr.Image?.Dispose();
            worker?.Dispose();
        }
        base.Dispose(disposing);
    }

    static Label TextLabel(int size, bool bold = false) => new Label {
        Dock = DockStyle.Fill, Font = new Font("Microsoft YaHei UI", size, bold ? FontStyle.Bold : FontStyle.Regular),
        ForeColor = Ink, AutoEllipsis = true, UseMnemonic = false
    };

    static Button ActionButton(string title) => new Button {
        Text = title, Dock = DockStyle.Fill, FlatStyle = FlatStyle.Flat, Margin = new Padding(0, 0, 7, 7)
    };

    static TableLayoutPanel Card() => new TableLayoutPanel {
        Dock = DockStyle.Fill, ColumnCount = 1, BackColor = Color.White, Padding = new Padding(17)
    };
}
