//
//  jinn-math.js
//  Jinn
//
//  Copyright © 2026 weltraa.
//  Co-Authored with Claude Opus 5.5.
//  Licensed under the MIT License. See LICENSE.
//

// Two-phase genie modeled on the macOS minimize animation:
//
//   Phase 1 (bend):  the window's leading edge sweeps to the panel button
//                    while the sides curve into a funnel.
//   Phase 2 (drain): the funnel freezes in place and the rest of the window
//                    pours through it until it disappears into the button.
//
// The funnel is anchored to the window's resting position, so during the
// drain its shape stays perfectly still: the defining trait of the original
// effect. Restoring runs the same mapping with progress reversed, which
// yields the exact mirror animation for free.
//
// Rects are {x, y, width, height} in screen coordinates. Vertex positions
// are relative to the window's texture: pixels from its top-left corner.

// Fraction of the animation spent bending the window into the funnel.
const BEND_END = 0.35;
// The drain starts before the bend settles, so both phases read as one
// continuous gesture instead of two movements with a kink.
const DRAIN_START = 0.7 * BEND_END;

// How much the funnel walls curve: 0 is a straight taper, while 1 keeps the
// window wide for longer and then pinches hard near the mouth, which is
// what gives the genie its "hips".
const CURVE = 0.7;
// The walls blend a straight line, a soft S-curve and a sharp one. The
// weights only depend on CURVE, so they're computed once.
const STRAIGHT_WEIGHT = (1 - CURVE) ** 2;
const SOFT_WEIGHT = 2 * CURVE * (1 - CURVE);
const SHARP_WEIGHT = CURVE ** 2;

// The mouth is never narrower than this, in pixels.
const MIN_MOUTH_SIZE = 2;

function clamp(value, min, max) {
  return Math.min(max, Math.max(min, value));
}

function lerp(from, to, amount) {
  return from + (to - from) * amount;
}

// Eases 0..1 with zero slope at both ends.
function smoothstep(value) {
  const t = clamp(value, 0, 1);
  return t * t * (3 - 2 * t);
}

// Like smoothstep, but flatter at both ends. Expects t in 0..1.
function smootherstep(t) {
  return t * t * t * (t * (t * 6 - 15) + 10);
}

// How far the funnel has narrowed at s: 0 keeps the window's width and 1
// is the button's. s runs from 0 at the window's resting far edge to 1 at
// the mouth, and must be in 0..1.
function wallProfile(s) {
  const soft = smootherstep(s);
  const sharp = smootherstep(soft);
  return STRAIGHT_WEIGHT * s + SOFT_WEIGHT * soft + SHARP_WEIGHT * sharp;
}

// Picks the monitor edge the button sits closest to; ties favour the bottom.
function closestSide(icon, monitor) {
  const gaps = [
    ['bottom', monitor.y + monitor.height - (icon.y + icon.height)],
    ['top', icon.y - monitor.y],
    ['right', monitor.x + monitor.width - (icon.x + icon.width)],
    ['left', icon.x - monitor.x],
  ];
  return gaps.reduce((best, gap) => (gap[1] < best[1] ? gap : best))[0];
}

// Precomputes everything that stays constant for one animation. texture is
// where the window's texture sits on screen. The mouth sits on the monitor
// border, so the window slides under the panel, into the "dock", rather
// than stopping in front of it.
function makeSpec(texture, icon, monitor) {
  const side = closestSide(icon, monitor);
  const vertical = side === 'bottom' || side === 'top';
  // Whether the window dives toward growing coordinates (down or right).
  const forward = side === 'bottom' || side === 'right';

  // Splits a rect into [start, size] along the dive or across it.
  const along = r => (vertical ? [r.y, r.height] : [r.x, r.width]);
  const across = r => (vertical ? [r.x, r.width] : [r.y, r.height]);

  const [textureStart, length] = along(texture);
  const [monitorStart, monitorSize] = along(monitor);
  const [textureCross, crossSize] = across(texture);
  const [iconCross, iconSize] = across(icon);

  // From here on, positions are relative to the texture.
  const mouth = monitorStart + (forward ? monitorSize : 0) - textureStart;
  // The texture edge farthest from the mouth anchors the funnel (s = 0).
  const farEdge = forward ? 0 : length;
  const span = mouth - farEdge;

  return {
    width: texture.width,
    height: texture.height,
    vertical,
    forward,
    length,
    mouth,
    farEdge,
    // Zero only if the window already rests on the mouth: no funnel then.
    invSpan: span !== 0 ? 1 / span : 0,
    crossSize,
    iconStart: iconCross - textureCross,
    iconSize: Math.max(MIN_MOUTH_SIZE, iconSize),
  };
}

// Per-frame state: the spec plus where the dive is at this progress. Each
// phase is eased on its own, so a linear Clutter transition already gets
// soft starts and landings.
function makeFrame(spec, progress) {
  const bend = smoothstep(progress / BEND_END);
  const drain = smoothstep((progress - DRAIN_START) / (1 - DRAIN_START));

  // Both texture edges slide to the mouth: the one leading the dive moves
  // with the bend, and the trailing one with the drain.
  const [startWeight, endWeight] = spec.forward
    ? [drain, bend]
    : [bend, drain];

  return {
    ...spec,
    bend,
    // Where the texture's edges are along the dive: the one at t = 0 (top
    // or left) and the one at t = 1 (bottom or right).
    start: lerp(0, spec.mouth, startWeight),
    end: lerp(spec.length, spec.mouth, endWeight),
  };
}

// Hot path: runs once per mesh vertex per frame. Reads the vertex's texture
// coordinates (0..1) and writes its deformed position.
function deformVertex(frame, vertex) {
  // t runs along the dive and u across it.
  const t = frame.vertical ? vertex.ty : vertex.tx;
  const u = frame.vertical ? vertex.tx : vertex.ty;

  const along = lerp(frame.start, frame.end, t);
  const s = clamp((along - frame.farEdge) * frame.invSpan, 0, 1);

  // At this point of the dive, the window's span across it narrows toward
  // the button's by pull.
  const pull = frame.bend * wallProfile(s);
  const rowStart = lerp(0, frame.iconStart, pull);
  const rowSize = lerp(frame.crossSize, frame.iconSize, pull);
  const across = rowStart + u * rowSize;

  if (frame.vertical) {
    vertex.x = across;
    vertex.y = along;
  } else {
    vertex.x = along;
    vertex.y = across;
  }
}

const JinnMath = {
  makeSpec,
  makeFrame,
  deformVertex,
};

module.exports = JinnMath;
