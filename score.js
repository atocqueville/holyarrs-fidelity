// The Fidelity score of an episode, in the page. It is the same calculation as score.go and
// fileFromCopy / episodeRows in library.go: the page scores the episodes of a season when the season
// opens, so the Go code only has to score the movies, the shows and the seasons.
// A test (TestScoreJSMatchesGo) runs both on the same files and wants the same answers, so change
// both together.
var Fidelity = (function () {
  'use strict';
  var AUDIO_MBPS = { truehd: 4.0, dtshd: 3.5, eac3: 0.45, dts: 1.5, ac3: 0.45, aac: 0.3, opus: 0.15 };
  var CODEC_EFF = { hevc: 1.5, av1: 1.8, vp9: 1.3, h264: 1.0 };
  var REF_MBPS = { 2160: 5.5, 1080: 3.5, 720: 2.0, 480: 1.0 };
  var CAP_NOTE = { 2160: 10, 1080: 9.5, 720: 7, 480: 5 };
  var AUDIO_BASE = { eac3: 8.5, dts: 8, ac3: 7.5, aac: 7, opus: 8, vorbis: 6.5 };
  function has(o, k) { return Object.prototype.hasOwnProperty.call(o, k); }

  // A file as the score sees it: {size (bytes), runtime (seconds), year, res, video, audio, chans, fps, depth}.
  function totalMbps(f) { return f.size * 8 / Math.max(f.runtime, 1) / 1e6; }
  function audioNote(f) {
    var lossless = f.audio === 'truehd' || f.audio === 'dtshd' || f.audio === 'flac';
    if (f.chans === '1.0' || f.chans === '1') return f.year <= 1950 ? 7 : 4;
    var b = has(AUDIO_BASE, f.audio) ? AUDIO_BASE[f.audio] : 0;
    if (lossless) b = 10; else if (!has(AUDIO_BASE, f.audio)) b = 6.5;
    if ((f.chans === '2.0' || f.chans === '2') && !lossless) b = f.year <= 1980 ? 7.5 : 6;
    if (f.chans === '7.1') b = Math.min(10, b + 0.5);
    return b;
  }
  function audioRate(f) { return has(AUDIO_MBPS, f.audio) ? AUDIO_MBPS[f.audio] : 0.4; }
  function videoMbps(f) { return Math.max(totalMbps(f) - audioRate(f), 0.2); }
  function refFor(f) {
    var y = f.year || 2000, res = has(REF_MBPS, f.res) ? f.res : 480, ref = REF_MBPS[res];
    if (y <= 1965) ref *= 0.6; else if (y <= 1985) ref *= 0.8;
    return ref * fpsFactor(f.fps);
  }
  // How many more bits a file needs because it has more images a second than the 24 the references are for.
  function fpsFactor(fps) { return Math.max(1, Math.min(2.5, (fps || 0) / 24)); }
  // A 10-bit (or more) encode counts for 10% more: it holds the same picture with a little less bitrate.
  function codecEff(f) { return (has(CODEC_EFF, f.video) ? CODEC_EFF[f.video] : 0.7) * (f.depth >= 10 ? 1.1 : 1); }
  function videoNote(f, vm) {
    var res = has(REF_MBPS, f.res) ? f.res : 480;
    var raw = 10 * (1 - Math.exp(-vm * codecEff(f) / refFor(f)));
    if (raw >= CAP_NOTE[res]) return { v: CAP_NOTE[res], capped: true };
    return { v: raw, capped: false };
  }
  function note(f) {
    var v = videoNote(f, videoMbps(f)).v;
    return Math.round((0.85 * v + 0.15 * audioNote(f)) * 10) / 10;
  }
  function resName(res) { return res >= 2160 ? '4K' : res + 'p'; }
  function codecName(v) { return v === 'h264' ? 'H.264' : v === 'hevc' ? 'HEVC' : v.toUpperCase(); }
  // What holds a file's score back: its bitrate, its audio, or its resolution's ceiling.
  function limit(f) {
    var vm = videoMbps(f), vn = videoNote(f, vm), v = vn.v, capped = vn.capped;
    var audioGain = 0.15 * (10 - audioNote(f)), videoGain = 0;
    if (!capped) videoGain = 0.85 * (videoNote(f, vm * 1.5).v - v);
    var worth = 0.2;
    if (!capped && v < 9 && videoGain >= audioGain && videoGain >= worth) {
      var target = Math.log(10) * refFor(f) / codecEff(f) + audioRate(f);
      return { head: 'Held back by its bitrate', short: 'low bitrate',
        detail: totalMbps(f).toFixed(1) + ' Mb/s is low for ' + resName(f.res) + ' ' + codecName(f.video) +
          '. About ' + target.toFixed(0) + ' Mb/s would score 90 on the video.' };
    }
    if (audioGain >= worth) {
      return { head: 'Held back by its audio', short: 'audio',
        detail: f.audio.toUpperCase() + ' ' + f.chans + ' is the weak spot. Lossless audio would add about ' +
          Math.round(audioGain * 10) + ' points.' };
    }
    if (capped && f.res < 2160) {
      return { head: 'Held back by its resolution', short: 'resolution cap',
        detail: resName(f.res) + ' tops out at ' + Math.floor(CAP_NOTE[f.res] * 10) + '. Only a 4K file can score higher.' };
    }
    return { head: 'Nothing holds it back', short: 'no weak spot', detail: 'Close to the best this film can score.' };
  }

  // fileFromCopy reads a HolyArrs file (State, Role, Size, ReleaseName, MediaInfo) the way library.go does.
  function fileFromCopy(f, year, runtime) {
    var m = f.MediaInfo || {}, w = m.width || 0, h = m.height || 0, res = 480;
    if (w >= 3000 || h >= 1700) res = 2160;
    else if (w >= 1700 || h >= 900) res = 1080;
    else if (w >= 1100 || h >= 620) res = 720;
    var secs = m.runtime_seconds > 0 ? m.runtime_seconds : 0;
    var ac = String(m.audio_codec || '').toLowerCase().split('-').join('');
    if (ac === '') ac = 'ac3'; else if (ac === 'ec3') ac = 'eac3';
    if (ac.indexOf('dtshd') > -1 || ac.indexOf('dts_hd') > -1) ac = 'dtshd';
    var vc = String(m.video_codec || '').toLowerCase() || 'h264';
    var ch = typeof m.audio_channels === 'string' && m.audio_channels !== '' ? m.audio_channels : '5.1';
    var fps = Number(m.frame_rate) > 0 ? Number(m.frame_rate) : 0;
    return { size: f.Size, runtime: secs || runtime, year: year, res: res, video: vc, audio: ac, chans: ch, fps: fps, depth: Number(m.bit_depth) > 0 ? Number(m.bit_depth) : 0, hasSeconds: secs > 0 };
  }

  function round1(x) { return Math.floor(x * 10 + 0.5) / 10; }

  // scoreFile scores one file, {size, runtime, year, res, video, audio, chans, fps, depth}: what the page shows of a movie.
  function scoreFile(f) {
    return { note: note(f), res: f.res, video: f.video, audio: f.audio, chans: f.chans,
      mbps: round1(totalMbps(f)), gb: round1(f.size / 1e9), limit: limit(f) };
  }

  // analysed says HolyArrs has read the file (library.go does the same): a file it has not read is left out.
  function analysed(f) {
    var m = f.MediaInfo;
    return !!m && ((m.width || 0) > 0 || (m.height || 0) > 0 || !!m.video_codec);
  }

  // episodeRows scores the episodes of a show that have a file, from GET /titles/{id}/episodes?files=1.
  // title is {year, runtime (minutes)}. A file that holds several episodes (one file_id on each) gives
  // each its share: the size divided by their number, the running time of one episode.
  function episodeRows(episodes, title) {
    var picks = [], share = {};
    episodes.forEach(function (e) {
      var best = null, id = 0;
      (e.slots || []).forEach(function (sl) {
        var f = sl.file;
        if (!f || f.State !== 'present' || (f.Role && f.Role !== 'main') || !analysed(f)) return;
        if (!best || f.Size > best.Size) { best = f; id = sl.file_id || 0; }
      });
      if (!best) return;
      picks.push({ ep: e, f: best, id: id });
      if (id) share[id] = (share[id] || 0) + 1;
    });
    return picks.map(function (p) {
      var rt = (title.runtime || 0) * 60;
      if (p.ep.runtime > 0) rt = p.ep.runtime * 60;
      if (rt === 0) rt = 45 * 60;
      var file = fileFromCopy(p.f, title.year, rt), n = share[p.id] || 0;
      if (p.id && n > 1) {
        file.size = Math.round(file.size / n);
        if (file.hasSeconds) file.runtime = file.runtime / n; // the whole file's running time, cut between its episodes
      }
      var pad = function (x) { return (x < 10 ? '0' : '') + x; };
      var label = 'S' + pad(p.ep.season) + 'E' + pad(p.ep.episode);
      if (p.ep.name) label += ' · ' + p.ep.name;
      var r = scoreFile(file);
      r.film = label; r.season = p.ep.season;
      return r;
    });
  }

  return { note: note, limit: limit, scoreFile: scoreFile, fileFromCopy: fileFromCopy, episodeRows: episodeRows };
})();
if (typeof module !== 'undefined') module.exports = Fidelity;
