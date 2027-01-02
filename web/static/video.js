'use strict';

// Steps that are read from one video with many patterns in it. The server
// follows the video; this only starts it, shows how far it is, and offers the
// files one by one instead. Uses the helpers in app.js.

const videoRunning = () => !!(state.video && state.video.running);

// renderVideo fills the part of the step card that is about the video.
function renderVideo(st) {
  const v = st.video, run = state.video;
  $('video-row').hidden = !v;
  $('video-was').hidden = !v || (videoRunning() && run.found);
  if (v) $('video-was').textContent = `On a USB stick made with an earlier version, it is called “${v.was}”. Two files there start with 00, and this is the ${v.file.startsWith('00') ? 'first' : 'second'}.`;
  $('video-wrong').hidden = true;
  $('use-video').hidden = !st.mayVideo;
  if (!v) return;
  const on = videoRunning();
  $('video-start').hidden = on;
  $('video-start').textContent = run && run.error ? 'Start again' : 'Start';
  $('video-start').disabled = busy;
  $('video-stop').hidden = !on;
  $('video-files').hidden = on || st.kind !== 'read'; // the finder has no separate files
  $('video-bar').hidden = !on || !run.found;
  $('video-error').hidden = on || !run || !run.error;
  if (run && run.error) {
    $('video-error').textContent = `That didn't work: ${run.error}.` +
      (run.tooSlow ? ` Make the pattern files again in Setup, with ${st.kind === 'read' ? '“Slow meter” under the options, or play the files one by one' : '“Slow meter” under the options'}.` : '') +
      (run.badSpeed ? ` Files made with an earlier version can do that. Make the pattern files again in Setup and copy them to the USB stick${st.kind === 'read' ? ', or play the files one by one' : ''}.` : '');
  }
  $('video-slow').hidden = on || !run || !run.error || run.badSpeed || state.session.setup.hold >= 30;
  if (!on) { $('video-left').textContent = ''; return; }
  $('video-bar').max = run.total;
  $('video-bar').value = run.done;
  const wrong = !run.found && run.playing;
  $('video-wrong').hidden = !wrong;
  if (wrong) $('video-wrong').textContent = `The TV seems to be playing “${run.playing}”. Stop it, and play “${v.file}” from the beginning. You don't need to press anything here.`;
  $('step-message').textContent = run.found
    ? `The app is reading ${run.pattern}. Leave the TV and the meter alone.`
    : 'Play the video now, from the beginning. It can take two minutes before the app knows where in the video it is.';
  $('video-left').textContent = run.found ? `Pattern ${run.done} of ${run.total}. ${left(run.left)}` : 'Looking for the video…' + (run.readings
    ? ` The meter has taken ${run.readings} ${run.readings === 1 ? 'reading' : 'readings'}. The newest is ${nits(run.nits)} nits, and it should change as the patterns do.` : '');
  schedulePoll(1000);
}

function left(seconds) {
  const m = Math.ceil(seconds / 60);
  return seconds < 60 ? 'Less than a minute left.' : `About ${m} minutes left.`;
}

async function video(action) {
  if (busy) return;
  showError(null);
  try {
    await api('POST', '/api/video/' + action);
  } catch (e) { showError(e); }
  await refresh();
}

function bindVideo() {
  $('video-start').addEventListener('click', () => video('start'));
  $('video-stop').addEventListener('click', () => video('stop'));
  $('video-files').addEventListener('click', () => video('files'));
  $('video-slow').addEventListener('click', () => video('slow'));
  $('use-video').addEventListener('click', () => video('use'));
}
