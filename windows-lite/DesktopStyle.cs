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
        Button button = primary && !HighContrast ? new PrimaryButton() : new Button();
        button.AutoSize = true;
        button.AutoSizeMode = AutoSizeMode.GrowAndShrink;
        button.Text = text;
        button.UseMnemonic = false;
        button.Padding = new Padding(13, 6, 13, 6);
        button.Margin = new Padding(0, 0, 8, 6);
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

    public static RichTextBox TextArea(bool monospace = false) => new RichTextBox {
        ScrollBars = RichTextBoxScrollBars.Vertical, WordWrap = true, ReadOnly = true, DetectUrls = false,
        Dock = DockStyle.Fill, BackColor = Card, ForeColor = Ink,
        Font = new Font(monospace ? "Consolas" : "Segoe UI", 10),
        AccessibleName = monospace ? "JSON 诊断报告" : "详细信息"
    };
}

// WinForms supplies its own disabled text color even when ForeColor is white.
// Paint the accent button explicitly while retaining Button input and focus.
sealed class PrimaryButton : Button
{
    static readonly Color HoverColor = Color.FromArgb(0, 82, 158);
    static readonly Color PressedColor = Color.FromArgb(0, 66, 133);
    static readonly Color DisabledColor = Color.FromArgb(94, 112, 136);

    protected override void OnPaint(PaintEventArgs e) {
        bool highContrast = SystemInformation.HighContrast;
        bool hovered = ClientRectangle.Contains(PointToClient(Cursor.Position));
        bool pressed = hovered && Capture && (Control.MouseButtons & MouseButtons.Left) != 0;
        Color background = highContrast ? (Enabled ? SystemColors.Highlight : SystemColors.Control)
            : !Enabled ? DisabledColor : pressed ? PressedColor : hovered ? HoverColor : DesktopStyle.Blue;
        Color foreground = highContrast ? (Enabled ? SystemColors.HighlightText : SystemColors.GrayText) : Color.White;
        e.Graphics.Clear(background);
        TextRenderer.DrawText(e.Graphics, Text, Font, ClientRectangle, foreground,
            TextFormatFlags.HorizontalCenter | TextFormatFlags.VerticalCenter | TextFormatFlags.SingleLine |
            TextFormatFlags.NoPrefix | TextFormatFlags.PreserveGraphicsClipping);
        if (Enabled && Focused && ShowFocusCues) {
            var focus = Rectangle.Inflate(ClientRectangle, -3, -3);
            if (focus.Width > 0 && focus.Height > 0)
                ControlPaint.DrawFocusRectangle(e.Graphics, focus, foreground, background);
        }
    }

    protected override void OnEnabledChanged(EventArgs e) { base.OnEnabledChanged(e); Invalidate(); }
    protected override void OnMouseEnter(EventArgs e) { base.OnMouseEnter(e); Invalidate(); }
    protected override void OnMouseLeave(EventArgs e) { base.OnMouseLeave(e); Invalidate(); }
}

// Each card sizes to its content. Text is remeasured whenever the card width
// changes, independently of the form's DPI or the width of adjacent cards.
sealed class DesktopCard : TableLayoutPanel
{
    int wrapWidth;

    public DesktopCard() {
        DoubleBuffered = true;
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
        if (control is ComboBox || control is TextBox) control.Margin = new Padding(3, 3, 3, 11);
        RowStyles.Add(new RowStyle(SizeType.AutoSize));
        wrapWidth = 0;
        Controls.Add(control, 0, RowCount++);
        WrapText();
    }

    protected override void OnSizeChanged(EventArgs e) {
        base.OnSizeChanged(e);
        WrapText();
    }

    void WrapText() {
        int width = Math.Max(1, ClientSize.Width - Padding.Horizontal);
        if (wrapWidth == width) return;
        wrapWidth = width;
        // Each MaximumSize change can otherwise lay out the entire card.
        SuspendLayout();
        try {
            foreach (Control item in Controls) {
                if (!(item is Label || item is CheckBox || item is FlowLayoutPanel)) continue;
                var limit = new Size(Math.Max(1, width - item.Margin.Horizontal), 0);
                if (item.MaximumSize != limit) item.MaximumSize = limit;
            }
        } finally {
            ResumeLayout();
        }
    }
}

sealed class DeviceList : ListView
{
    public DeviceList() { DoubleBuffered = true; }
}

sealed class OverviewGrid : TableLayoutPanel
{
    public OverviewGrid() { DoubleBuffered = true; }
}

// Keep the cards in the scrolling control itself. Its last child's
// bottom edge determines the scroll range, even after a width or DPI change.
sealed class SectionPage : FlowLayoutPanel
{
    int sectionWidth;

    public SectionPage() {
        DoubleBuffered = true;
        Dock = DockStyle.Fill;
        Padding = new Padding(24, 18, 24, 15);
        BackColor = DesktopStyle.Canvas;
        AutoScroll = true;
        FlowDirection = FlowDirection.TopDown;
        WrapContents = false;
    }

    public void AddSection(Control section) {
        section.Dock = DockStyle.None;
        sectionWidth = 0;
        Controls.Add(section);
    }

    protected override void OnLayout(LayoutEventArgs e) {
        // Reserve the scrollbar gutter so showing the bar cannot rewrap the
        // cards and repeatedly change their measured height.
        int width = Math.Max(1, Width - Padding.Horizontal - SystemInformation.VerticalScrollBarWidth);
        if (sectionWidth != width) {
            sectionWidth = width;
            foreach (Control section in Controls) {
                int available = Math.Max(1, width - section.Margin.Horizontal);
                var bound = new Size(available, 0);
                if (section.MaximumSize != bound) section.MaximumSize = bound;
                if (section.MinimumSize != bound) section.MinimumSize = bound;
            }
        }
        base.OnLayout(e);
    }
}

sealed class DesktopPage : Panel
{
    readonly Panel viewport = new Panel { Dock = DockStyle.Fill };
    readonly TableLayoutPanel stack = new TableLayoutPanel {
        AutoSizeMode = AutoSizeMode.GrowAndShrink, ColumnCount = 1
    };
    bool updatingScroll;

    public DesktopPage(bool fill = false) {
        DoubleBuffered = true;
        Dock = DockStyle.Fill;
        Padding = new Padding(24, 18, 24, 15);
        BackColor = DesktopStyle.Canvas;
        stack.Dock = fill ? DockStyle.Fill : DockStyle.Top;
        stack.AutoSize = !fill;
        stack.ColumnStyles.Add(new ColumnStyle(SizeType.Percent, 100));
        viewport.Controls.Add(stack);
        Controls.Add(viewport);
        if (!fill) {
            stack.SizeChanged += (_, __) => UpdateScroll();
            viewport.ClientSizeChanged += (_, __) => UpdateScroll();
        }
    }

    public void AddSection(Control control, bool fill = false) {
        stack.RowStyles.Add(fill ? new RowStyle(SizeType.Percent, 100) : new RowStyle(SizeType.AutoSize));
        stack.Controls.Add(control, 0, stack.RowCount++);
    }

    void UpdateScroll() {
        if (updatingScroll || viewport.ClientSize.Height <= 0) return;
        bool overflow = stack.Height > viewport.ClientSize.Height;
        if (viewport.AutoScroll == overflow) return;
        updatingScroll = true;
        try {
            if (!overflow) viewport.AutoScrollPosition = Point.Empty;
            viewport.AutoScroll = overflow;
        } finally {
            updatingScroll = false;
        }
    }
}
