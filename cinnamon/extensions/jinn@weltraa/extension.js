//
//  extension.js
//  Jinn
//
//  Copyright © 2026 weltraa.
//  Co-Authored with Claude Opus 5.5.
//  Licensed under the MIT License. See LICENSE.
//

const Clutter = imports.gi.Clutter;
const GObject = imports.gi.GObject;
const Main = imports.ui.main;

const JinnMath = require('./jinn-math');

const EFFECT_NAME = 'jinn';
const PROPERTY = `@effects.${EFFECT_NAME}.progress`;
const DURATION = 400; // ms
const MESH_TILES = 20; // per axis: 441 vertices instead of the default 1089
const FALLBACK_ICON_SIZE = 48; // px, for windows without a panel button

// WHAT it's animated
// TODO: can it be 'let' instead of 'var'?
var DeformEffect = GObject.registerClass(
  {
    // Unique across all of Cinnamon. Includes Date.now() because Cinnamon
    // re-reads the file when the extension is re-enabled, and a repeated
    // name would throw an error.
    GTypeName: `JinnDeformEffect_${Date.now()}_` +
        `${Math.floor(Math.random() * 65536)}`,
    Properties: {
      'progress': GObject.ParamSpec.double(
        'progress',
        'progress',
        'progress',
        GObject.ParamFlags.READWRITE,
        0, 1, 0
      )
    }
  },

  class JinnDeformEffect extends Clutter.DeformEffect {
    _init(geometry, minimize) {
      super._init({ x_tiles: MESH_TILES, y_tiles: MESH_TILES });
      this.geometry = geometry; // {origin, icon, monitor} on screen
      this.minimize = minimize; // true = minimize, false = restore
      this._progress = minimize ? 0 : 1;
      // Built on the first paint, once the texture's size is known.
      this._spec = null;
      this._frame = null;
    }

    get progress() {
      return this._progress;
    }

    set progress(val) {
      this._progress = val;
      if (this._spec)
        this._frame = JinnMath.makeFrame(this._spec, val);
      this.invalidate(); // calls vfunc_deform_vertex again
      this.get_actor()?.get_parent()?.queue_redraw();
    }

    // Called for every vertex of a mesh laid over the window,
    // on every frame.
    vfunc_deform_vertex(width, height, vertex) {
      // The texture is usually a bit bigger than the window, because it
      // includes the shadow, and its size is only known here. Building the
      // spec from it keeps progress 0 pixel-exact.
      if (width !== this._spec?.width || height !== this._spec?.height) {
        const { origin, icon, monitor } = this.geometry;
        const texture = { x: origin.x, y: origin.y, width, height };
        this._spec = JinnMath.makeSpec(texture, icon, monitor);
        this._frame = JinnMath.makeFrame(this._spec, this._progress);
      }
      JinnMath.deformVertex(this._frame, vertex);
    }

    // The deformed window reaches far past its own bounds, so its paint
    // volume is reported as unknown and Clutter won't clip it.
    vfunc_modify_paint_volume(volume) {
      return false;
    }
  }
);

// WHEN it's animated
class JinnController {
  constructor() {
    this._wm = global.window_manager;
    this._nativeHandlerIDs = [];
    this._signalIds = [];
  }

  enable() {
    // If we only added our own handlers, both would run on minimize.
    // Cinnamon would play its own animation and also tell Muffin it had
    // finished, so the window would be hidden while ours is still trying
    // to animate it.
    // The native handlers must be blocked, not disconnected: once
    // disconnected they couldn't be reconnected, since we don't have the
    // original function.
    this._nativeHandlerIDs = ['minimize', 'unminimize'].map(
      signal => GObject.signal_handler_find(this._wm, { signalId: signal })
    );
    this._nativeHandlerIDs.forEach(
      id => GObject.signal_handler_block(this._wm, id)
    );

    // IDs are cached to disconnect them in disable().
    this._signalIds = [
      this._wm.connect(
        'minimize', (wm, actor) => this._startAnimation(actor, true)
      ),
      this._wm.connect(
        'unminimize', (wm, actor) => this._startAnimation(actor, false)
      ),

      // Muffin asks to stop this window's running animation before starting
      // another one (e.g., minimizing while restoring). We have to end it
      // and notify Muffin right away: Cinnamon's handler doesn't know about
      // ours.
      this._wm.connect(
        'kill-window-effects', (wm, actor) => this._finishAnimation(actor)
      )
    ];
  }

  disable() {
    global.get_window_actors().forEach(actor => this._finishAnimation(actor));
    this._signalIds.forEach(id => this._wm.disconnect(id));
    this._nativeHandlerIDs.forEach(
      id => GObject.signal_handler_unblock(this._wm, id)
    );
  }

  _startAnimation(actor, minimize) {
    if (!Main.wm._shouldAnimate(actor)) {
      this._notifyMuffinDone(actor, minimize);
      return;
    }

    // Measured before adding the effect: once it's in, the window's paint
    // volume is unknown (see vfunc_modify_paint_volume).
    const effect = new DeformEffect(this._getGeometry(actor), minimize);
    actor.add_effect_with_name(EFFECT_NAME, effect);
    actor.show();

    actor.ease_property(PROPERTY, minimize ? 1 : 0, {
      duration: DURATION,
      // Linear on purpose: jinn-math.js already eases each phase.
      mode: Clutter.AnimationMode.LINEAR,
      onStopped: () => this._finishAnimation(actor),
    });
  }

  // Where the window starts and where it goes, in screen coordinates.
  _getGeometry(actor) {
    const metaWindow = actor.meta_window;

    // The effect deforms the window's texture, which covers its paint box:
    // the window plus its shadow.
    const [hasBox, box] = actor.get_paint_box();
    const origin = hasBox
      ? { x: box.x1, y: box.y1 }
      : { x: actor.x, y: actor.y };

    // Where the window goes: its panel button or, if there is none, the
    // bottom of its monitor, right below the window. The funnel's mouth is
    // on the edge of that monitor.
    const [hasIcon, iconRect] = metaWindow.get_icon_geometry();
    const monitorIndex = hasIcon
      ? global.display.get_monitor_index_for_rect(iconRect)
      : metaWindow.get_monitor();
    const monitor = global.display.get_monitor_geometry(monitorIndex);
    const icon = hasIcon
      ? iconRect
      : {
          x: actor.x + (actor.width - FALLBACK_ICON_SIZE) / 2,
          y: monitor.y + monitor.height - FALLBACK_ICON_SIZE,
          width: FALLBACK_ICON_SIZE,
          height: FALLBACK_ICON_SIZE,
        };

    return { origin, icon, monitor };
  }

  _finishAnimation(actor) {
    const effect = actor.get_effect(EFFECT_NAME);
    if (!effect) return;

    const minimize = effect.minimize;
    actor.remove_effect(effect);
    actor.remove_transition(PROPERTY);
    this._notifyMuffinDone(actor, minimize);
  }

  _notifyMuffinDone(actor, isMinimizing) {
    if(isMinimizing)
      this._wm.completed_minimize(actor);
    else
      this._wm.completed_unminimize(actor);
  }
};

// -- What Cinnamon calls: pseudo-main() -- //

let extension = null;

// extMetadata holds metadata.json info
function init(extMetadata) {
  extension = new JinnController(extMetadata);
}

function enable() {
  extension.enable();
}

function disable() {
  extension.disable();
  extension = null; // TODO: is this really needed?
}
