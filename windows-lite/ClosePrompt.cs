using System.Drawing;
using System.Windows.Forms;

sealed class ClosePrompt : Form
{
    readonly CheckBox remember = new CheckBox { Text = "以后不再询问", AutoSize = true };
    public bool Remember => remember.Checked;

    public ClosePrompt(Icon icon) {
        Text = "关闭 PPPoE 热点";
        Icon = icon;
        Font = new Font("Segoe UI", 10);
        AutoScaleMode = AutoScaleMode.Font;
        StartPosition = FormStartPosition.CenterParent;
        FormBorderStyle = FormBorderStyle.FixedDialog;
        ShowInTaskbar = false;
        MaximizeBox = false;
        MinimizeBox = false;
        AutoSize = true;
        AutoSizeMode = AutoSizeMode.GrowAndShrink;

        var tray = DesktopStyle.Button("缩小至托盘", true);
        var exit = DesktopStyle.Button("退出软件");
        var cancel = DesktopStyle.Button("取消");
        cancel.Margin = Padding.Empty;
        tray.DialogResult = DialogResult.Yes;
        exit.DialogResult = DialogResult.No;
        cancel.DialogResult = DialogResult.Cancel;
        AcceptButton = tray;
        CancelButton = cancel;

        var layout = new TableLayoutPanel {
            AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, ColumnCount = 1,
            Dock = DockStyle.Fill, Padding = new Padding(20)
        };
        layout.Controls.Add(DesktopStyle.Text("是否要退出软件还是缩小至托盘？"), 0, 0);
        remember.Margin = new Padding(0, 4, 0, 15);
        layout.Controls.Add(remember, 0, 1);
        var actions = DesktopStyle.Actions(tray, exit, cancel);
        actions.WrapContents = false;
        layout.Controls.Add(actions, 0, 2);
        Controls.Add(layout);
    }
}
