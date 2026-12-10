// Snow Moon login layout for Slick Greeter 2.2.6.
// SPDX-License-Identifier: GPL-3.0-only

namespace SnowMoon
{
    internal class Clock : Gtk.Box
    {
        private Gtk.Label date_label;
        private Gtk.Label time_label;
        private string time_format;

        public Clock (string format)
        {
            Object (orientation: Gtk.Orientation.VERTICAL);
            name = "minted-clock";
            halign = Gtk.Align.CENTER;
            time_format = format;

            date_label = new Gtk.Label (null);
            date_label.name = "minted-date";
            time_label = new Gtk.Label (null);
            time_label.name = "minted-time";
            add (date_label);
            add (time_label);
            update_labels ();
            uint timer = Timeout.add_seconds (1, update_labels);
            destroy.connect (() => { Source.remove (timer); });
        }

        private bool update_labels ()
        {
            var now = new DateTime.now_local ();
            var date = now.format ("%a %b %e");
            var time = now.format (time_format);
            if (date_label.label != date)
                date_label.label = date;
            if (time_label.label != time)
                time_label.label = time;
            return Source.CONTINUE;
        }

        private void size_label (Gtk.Label label, int pixels)
        {
            var font = new Pango.FontDescription ();
            font.set_absolute_size (pixels * Pango.SCALE);
            label.override_font (font);
        }

        public void fit_monitor (int height, int panel_height)
        {
            bool compact = height < 540;
            orientation = compact ? Gtk.Orientation.HORIZONTAL : Gtk.Orientation.VERTICAL;
            spacing = compact ? 8 : 0;
            margin_top = int.max (0, height / 12 - panel_height);
            size_label (date_label, (height / 37).clamp (16, 38));
            size_label (time_label, compact ? 28 : (height / 9).clamp (54, 150));
        }
    }

    internal int prompt_y (int height, int prompt_height, int border, int grid)
    {
        // PAM messages can change the size of the form after it opens.
        int free = int.max (0, height - prompt_height - 2 * border);
        int bottom_margin = int.min (free / 2, int.max (grid, height / 10));
        return free - bottom_margin;
    }

    internal void arrange_heading (Gtk.Grid grid, Gtk.Widget avatar,
                                   Gtk.Label user, Gtk.Widget message,
                                   Gtk.Widget session)
    {
        grid.column_homogeneous = true;
        avatar.halign = Gtk.Align.CENTER;
        avatar.margin_top = 0;
        avatar.margin_right = 0;
        user.halign = Gtk.Align.FILL;
        user.valign = Gtk.Align.CENTER;
        user.hexpand = true;
        user.xalign = 0.5f;
        message.halign = Gtk.Align.START;

        grid.child_set (message, "left-attach", 0);
        grid.child_set (avatar, "left-attach", 1);
        grid.child_set (session, "left-attach", 2);
        grid.child_set (user, "left-attach", 0, "top-attach", 1, "width", 3);
    }

    public const int AVATAR_SIZE = 64;
    internal const int SMALL_AVATAR_SIZE = 28;

    internal Cairo.Surface default_avatar (int size, int scale)
    {
        int pixels = size * scale;
        var image = new Cairo.ImageSurface (Cairo.Format.ARGB32, pixels, pixels);
        var cr = new Cairo.Context (image);
        cr.scale (pixels, pixels);
        cr.arc (0.5, 0.5, 0.5, 0, 2 * Math.PI);
        cr.clip ();
        cr.set_source_rgba (0.84, 0.88, 0.92, 0.90);
        cr.paint ();
        cr.set_source_rgb (0.28, 0.32, 0.38);
        cr.arc (0.5, 0.36, 0.16, 0, 2 * Math.PI);
        cr.fill ();
        cr.arc (0.5, 1.04, 0.42, 0, 2 * Math.PI);
        cr.fill ();
        image.set_device_scale (scale, scale);
        return image;
    }
}
