using System;
using System.Drawing;
using System.Windows.Forms;

static class DesktopStyle
{
    static bool HighContrast => SystemInformation.HighContrast;
    public static Color Canvas => HighContrast ? SystemColors.Window : Color.FromArgb(245, 247, 250);
    public static Color Rail => HighContrast ? SystemColors.Control : Color.FromArgb(233, 239, 246);
    public static Color Card => SystemColors.Window;
    public static Color Ink => SystemColors.WindowText;
    public static Color Muted => HighContrast ? SystemColors.WindowText : Color.FromArgb(77, 87, 102);
    public static Color Border => HighContrast ? SystemColors.WindowText : Color.FromArgb(209, 219, 231);
    public static Color Blue => HighContrast ? SystemColors.Highlight : Color.FromArgb(0, 95, 184);
    public static Color Selected => HighContrast ? SystemColors.Highlight : Color.FromArgb(213, 229, 250);

    public static Label Text(string text = "", int size = 10, bool bold = false) => new Label {
        AutoSize = true, UseMnemonic = false, Text = text, ForeColor = Ink,
        Font = new Font("Segoe UI", size, bold ? FontStyle.Bold : FontStyle.Regular),
        Margin = new Padding(0, 0, 0, 8)
    };

    public static Button Button(string text, bool primary = false) {
        var button = new Button {
            AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, Text = text, UseMnemonic = false,
            Padding = new Padding(13, 6, 13, 6), Margin = new Padding(0, 0, 8, 6)
        };
        if (!HighContrast) {
            button.FlatStyle = FlatStyle.Flat;
            button.FlatAppearance.BorderColor = primary ? Blue : Border;
            button.BackColor = primary ? Blue : Card;
            button.ForeColor = primary ? Color.White : Ink;
            button.UseVisualStyleBackColor = false;
        }
        return button;
    }

    public static FlowLayoutPanel Actions(params Control[] controls) {
        var row = new FlowLayoutPanel {
            AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink,
            Dock = DockStyle.Top, WrapContents = true, Margin = new Padding(0)
        };
        row.Controls.AddRange(controls);
        return row;
    }

    public static TextBox TextArea(bool monospace = false) => new TextBox {
        Multiline = true, ScrollBars = ScrollBars.Vertical, WordWrap = true, ReadOnly = true,
        Dock = DockStyle.Fill, BackColor = Card, ForeColor = Ink,
        Font = new Font(monospace ? "Consolas" : "Segoe UI", 10),
        AccessibleName = monospace ? "JSON 诊断报告" : "详细信息"
    };
}

// Each card sizes to its content. Text is remeasured whenever the card width
// changes, independently of the form's DPI or the width of adjacent cards.
sealed class DesktopCard : TableLayoutPanel
{
    public DesktopCard() {
        AutoSize = true;
        AutoSizeMode = AutoSizeMode.GrowAndShrink;
        ColumnCount = 1;
        ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        Dock = DockStyle.Top;
        BackColor = DesktopStyle.Card;
        Padding = new Padding(16, 13, 16, 12);
        Margin = new Padding(0, 0, 0, 14);
    }

    public void AddRow(Control control) {
        RowStyles.Add(new RowStyle(SizeType.AutoSize));
        Controls.Add(control, 0, RowCount++);
        WrapText();
    }

    protected override void OnSizeChanged(EventArgs e) {
        base.OnSizeChanged(e);
        WrapText();
    }

    void WrapText() {
        int width = Math.Max(1, ClientSize.Width - Padding.Horizontal);
        foreach (Control item in Controls) {
            if (!(item is Label || item is CheckBox || item is FlowLayoutPanel)) continue;
            var limit = new Size(Math.Max(1, width - item.Margin.Horizontal), 0);
            if (item.MaximumSize != limit) item.MaximumSize = limit;
        }
    }
}

sealed class DesktopPage : Panel
{
    readonly TableLayoutPanel stack = new TableLayoutPanel {
        Dock = DockStyle.Top, AutoSize = true, AutoSizeMode = AutoSizeMode.GrowAndShrink, ColumnCount = 1
    };

    public DesktopPage() {
        Dock = DockStyle.Fill;
        AutoScroll = true;
        Padding = new Padding(24, 18, 24, 15);
        BackColor = DesktopStyle.Canvas;
        stack.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        Controls.Add(stack);
    }

    public void AddSection(Control control) {
        stack.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        stack.Controls.Add(control, 0, stack.RowCount++);
    }
}
