const Meta = imports.gi.Meta;
const St = imports.gi.St;

const windows = new Map();
let mapSignal = 0;

function attach(actor) {
    const window = actor.get_meta_window();
    if (!window || window.get_window_type() !== Meta.WindowType.NORMAL ||
        (window.get_wm_class() || '').toLowerCase() !== 'kitty' || windows.has(actor))
        return;

    // Place the frosting below the client surface. The compositor then paints
    // Kitty's text and cursor sharply over it, even during a window animation.
    const glass = new St.Widget({
        reactive: false,
        // Cinnamon samples the backdrop once per blur pass on every repaint.
        style: 'background-color: rgba(18, 38, 51, 0.06); background-blur: 2px;'
    });
    actor.insert_child_at_index(glass, 0);
    const fit = () => {
        const frame = window.get_frame_rect();
        const buffer = window.get_buffer_rect();
        glass.set_position(frame.x - buffer.x, frame.y - buffer.y);
        glass.set_size(frame.width, frame.height);
    };
    fit();
    const size = window.connect('size-changed', fit);
    const destroy = actor.connect('destroy', () => {
        window.disconnect(size);
        windows.delete(actor);
    });
    windows.set(actor, { window, glass, size, destroy });
}

function init() {}

function enable() {
    mapSignal = global.window_manager.connect('map', (_, actor) => attach(actor));
    for (const actor of global.get_window_actors())
        attach(actor);
}

function disable() {
    global.window_manager.disconnect(mapSignal);
    for (const [actor, { window, glass, size, destroy }] of windows) {
        actor.disconnect(destroy);
        window.disconnect(size);
        glass.destroy();
    }
    windows.clear();
}
