// Device layer: miniaudio callbacks on one side, lock-free single-producer
// single-consumer rings on the other. The callbacks never enter Go.
#define NM_IMPL
#include "device.h"
#include <errno.h>
#include <pthread.h>
#include <sched.h>
#include <semaphore.h>
#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/syscall.h>
#include <sys/time.h>
#include <time.h>
#include <unistd.h>
#if defined(__SSE2__)
#include <immintrin.h>
#endif

#ifndef MCL_ONFAULT
#define MCL_ONFAULT 4
#endif

struct nm_sem { sem_t s; };

typedef struct {
	float *buf;
	uint32_t cap, ch; // cap is a power of two
	char pad0[64];
	_Atomic uint64_t w;
	char pad1[64];
	_Atomic uint64_t r;
	char pad2[64];
} nm_ring;

// clock is written by one callback thread and read by the engine.
typedef struct {
	_Atomic uint32_t seq;
	_Atomic uint64_t zero; // bits of a double
} nm_clock;

struct nm_dev {
	ma_context ctx;
	ma_device out, in;
	int have_ctx, have_out, have_in;
	nm_ring ro, ri;
	sem_t wake;
	nm_clock co, ci;
	_Atomic uint64_t silence, lost, underruns, overruns;
	_Atomic uint32_t max_request;
	_Atomic int stopped, rerouted, out_tid, in_tid;
	int primed, starving, fade;
	uint64_t pending_lost;
	uint64_t dev_out, dev_in; // frames exchanged in device time
	uint64_t pulse_at_out, pulse_at_in;
	struct timeval pulse_ts_out, pulse_ts_in;
	void *ptiming, *pupdate, *punref, *jrange, *adelay;
	int out_ready, in_ready;
};

double nm_now(void) {
	struct timespec t;
	clock_gettime(CLOCK_MONOTONIC, &t);
	return (double)t.tv_sec + (double)t.tv_nsec * 1e-9;
}

int nm_tid(void) { return (int)syscall(SYS_gettid); }

void nm_ftz(void) {
#if defined(__SSE2__)
	_mm_setcsr(_mm_getcsr() | 0x8040); // flush to zero, denormals are zero
#elif defined(__aarch64__)
	uint64_t v;
	__asm__ volatile("mrs %0, fpcr" : "=r"(v));
	v |= 1u << 24;
	__asm__ volatile("msr fpcr, %0" : : "r"(v));
#endif
}

int nm_set_rt(int prio) {
	struct sched_param p;
	memset(&p, 0, sizeof p);
	int lo = sched_get_priority_min(SCHED_FIFO), hi = sched_get_priority_max(SCHED_FIFO);
	p.sched_priority = prio < lo ? lo : prio > hi ? hi : prio;
	return pthread_setschedparam(pthread_self(), SCHED_FIFO | SCHED_RESET_ON_FORK, &p);
}

int nm_unset_rt(int tid) {
	struct sched_param p;
	memset(&p, 0, sizeof p);
	return sched_setscheduler(tid, SCHED_OTHER, &p) == 0 ? 0 : errno;
}

// Locking everything is only safe without a limit: otherwise later
// allocations would start to fail.
int nm_lock_memory(void) {
	struct rlimit l;
	if (getrlimit(RLIMIT_MEMLOCK, &l) != 0) return errno;
	if (l.rlim_cur != RLIM_INFINITY) {
		if (l.rlim_max != RLIM_INFINITY) return EPERM;
		l.rlim_cur = RLIM_INFINITY;
		if (setrlimit(RLIMIT_MEMLOCK, &l) != 0) return errno;
	}
	return mlockall(MCL_CURRENT | MCL_FUTURE | MCL_ONFAULT) == 0 ? 0 : errno;
}

nm_sem *nm_sem_new(void) {
	nm_sem *s = calloc(1, sizeof *s);
	sem_init(&s->s, 0, 0);
	return s;
}
void nm_sem_post(nm_sem *s) { sem_post(&s->s); }
static int sem_wait_ms(sem_t *s, int ms) {
	struct timespec t;
	clock_gettime(CLOCK_REALTIME, &t);
	t.tv_sec += ms / 1000;
	t.tv_nsec += (long)(ms % 1000) * 1000000L;
	if (t.tv_nsec >= 1000000000L) { t.tv_sec++; t.tv_nsec -= 1000000000L; }
	while (sem_timedwait(s, &t) != 0) {
		if (errno != EINTR) return 0;
	}
	return 1;
}
int nm_sem_wait(nm_sem *s, int ms) { return sem_wait_ms(&s->s, ms); }
void nm_sem_free(nm_sem *s) { sem_destroy(&s->s); free(s); }

// ---- rings ----

static int ring_init(nm_ring *r, uint32_t frames, uint32_t ch) {
	uint32_t cap = 64;
	while (cap < frames) cap <<= 1;
	r->cap = cap;
	r->ch = ch;
	size_t n = (size_t)cap * ch * sizeof(float);
	r->buf = calloc(1, n);
	if (!r->buf) return -1;
	mlock(r->buf, n); // fine if it is not allowed
	return 0;
}
static uint32_t ring_fill(nm_ring *r) {
	return (uint32_t)(atomic_load_explicit(&r->w, memory_order_acquire) - atomic_load_explicit(&r->r, memory_order_acquire));
}
static uint32_t ring_write(nm_ring *r, const float *src, uint32_t n) { // src NULL = silence
	uint64_t w = atomic_load_explicit(&r->w, memory_order_relaxed), rd = atomic_load_explicit(&r->r, memory_order_acquire);
	uint32_t space = r->cap - (uint32_t)(w - rd);
	if (n > space) n = space;
	uint32_t at = (uint32_t)w & (r->cap - 1), a = r->cap - at < n ? r->cap - at : n;
	size_t f = r->ch * sizeof(float);
	if (src) {
		memcpy(r->buf + (size_t)at * r->ch, src, a * f);
		memcpy(r->buf, src + (size_t)a * r->ch, (n - a) * f);
	} else {
		memset(r->buf + (size_t)at * r->ch, 0, a * f);
		memset(r->buf, 0, (n - a) * f);
	}
	atomic_store_explicit(&r->w, w + n, memory_order_release);
	return n;
}
static uint32_t ring_read(nm_ring *r, float *dst, uint32_t n) {
	uint64_t rd = atomic_load_explicit(&r->r, memory_order_relaxed), w = atomic_load_explicit(&r->w, memory_order_acquire);
	uint32_t have = (uint32_t)(w - rd);
	if (n > have) n = have;
	uint32_t at = (uint32_t)rd & (r->cap - 1), a = r->cap - at < n ? r->cap - at : n;
	size_t f = r->ch * sizeof(float);
	memcpy(dst, r->buf + (size_t)at * r->ch, a * f);
	memcpy(dst + (size_t)a * r->ch, r->buf, (n - a) * f);
	atomic_store_explicit(&r->r, rd + n, memory_order_release);
	return n;
}

// ---- clocks ----

static void clock_set(nm_clock *c, double zero) {
	uint64_t b;
	memcpy(&b, &zero, 8);
	atomic_store_explicit(&c->zero, b, memory_order_release);
	atomic_fetch_add_explicit(&c->seq, 1, memory_order_release);
}
static uint32_t clock_get(nm_clock *c, double *z) {
	uint32_t s = atomic_load_explicit(&c->seq, memory_order_acquire);
	uint64_t b = atomic_load_explicit(&c->zero, memory_order_acquire);
	memcpy(z, &b, 8);
	return s;
}

// The public layout of libpulse's pa_timing_info.
typedef struct {
	struct timeval timestamp;
	int synchronized_clocks;
	uint64_t sink_usec, source_usec, transport_usec;
	int playing;
	int write_index_corrupt;
	int64_t write_index;
	int read_index_corrupt;
	int64_t read_index;
} nm_pulse_timing;

typedef const nm_pulse_timing *(*pulse_timing_fn)(void *);
typedef void *(*pulse_update_fn)(void *, void *, void *);
typedef void (*pulse_unref_fn)(void *);
typedef struct { uint32_t min, max; } nm_jrange;
typedef int (*alsa_delay_fn)(void *, long *);
typedef void (*jack_range_fn)(void *, int, nm_jrange *);

// pulse_clock asks the server where the stream is and turns the last answer
// into the time frame 0 passes the hardware.
static void pulse_clock(nm_dev *d, int capture, double now) {
	ma_device *m = capture ? &d->in : &d->out;
	void *st = capture ? (void *)m->pulse.pStreamCapture : (void *)m->pulse.pStreamPlayback;
	uint64_t *at = capture ? &d->pulse_at_in : &d->pulse_at_out;
	struct timeval *last = capture ? &d->pulse_ts_in : &d->pulse_ts_out;
	if (!st || !d->ptiming || !d->pupdate) return;
	const nm_pulse_timing *ti = ((pulse_timing_fn)d->ptiming)(st);
	if (ti && (ti->timestamp.tv_sec != last->tv_sec || ti->timestamp.tv_usec != last->tv_usec)) {
		*last = ti->timestamp;
		int corrupt = capture ? ti->write_index_corrupt : ti->read_index_corrupt;
		int64_t idx = capture ? ti->write_index : ti->read_index;
		if (!corrupt && idx > 0 && (capture || ti->playing)) {
			struct timeval wall;
			gettimeofday(&wall, NULL);
			double age = (double)(wall.tv_sec - last->tv_sec) + (double)(wall.tv_usec - last->tv_usec) * 1e-6;
			double t = now - age;
			if (capture) t += ((double)ti->sink_usec - (double)ti->source_usec) * 1e-6;
			else t += (double)ti->sink_usec * 1e-6;
			double bpf, rate;
			if (capture) { bpf = ma_get_bytes_per_frame(m->capture.internalFormat, m->capture.internalChannels); rate = m->capture.internalSampleRate; }
			else { bpf = ma_get_bytes_per_frame(m->playback.internalFormat, m->playback.internalChannels); rate = m->playback.internalSampleRate; }
			if (age >= 0 && age < 1) clock_set(capture ? &d->ci : &d->co, t - (double)idx / bpf / rate);
		}
	}
	uint64_t ms = (uint64_t)(now * 1000);
	if (ms - *at >= 40) {
		*at = ms;
		void *op = ((pulse_update_fn)d->pupdate)(st, NULL, NULL);
		if (op && d->punref) ((pulse_unref_fn)d->punref)(op);
	}
}

// device_clock records when the first frame of this callback meets the hardware.
static void device_clock(nm_dev *d, int capture, uint32_t frames) {
	ma_device *m = capture ? &d->in : &d->out;
	double now = nm_now(), rate = m->sampleRate;
	uint64_t first = capture ? d->dev_in : d->dev_out;
	double lat = 0;
	switch (d->ctx.backend) {
	case ma_backend_pulseaudio:
		pulse_clock(d, capture, now);
		return;
	case ma_backend_alsa: {
		long n = 0;
		ma_ptr pcm = capture ? m->alsa.pPCMCapture : m->alsa.pPCMPlayback;
		if (pcm && d->adelay && ((alsa_delay_fn)d->adelay)(pcm, &n) == 0 && n > 0)
			lat = (double)n / (capture ? m->capture.internalSampleRate : m->playback.internalSampleRate);
		if (capture) lat += frames / rate; // this block has already left the kernel
		break;
	}
	case ma_backend_jack: {
		nm_jrange r = {0, 0};
		void *port = NULL;
		if (capture && m->jack.ppPortsCapture) port = m->jack.ppPortsCapture[0];
		if (!capture && m->jack.ppPortsPlayback) port = m->jack.ppPortsPlayback[0];
		if (d->jrange && port) ((jack_range_fn)d->jrange)(port, capture ? 0 : 1, &r);
		lat = r.max / rate;
		break;
	}
	default:
		if (capture) lat = frames / rate;
	}
	clock_set(capture ? &d->ci : &d->co, (capture ? now - lat : now + lat) - (double)first / rate);
}

// ---- callbacks ----

static int nm_cb_prio = 75;

static void on_play(ma_device *m, void *out, const void *in, ma_uint32 frames) {
	nm_dev *d = m->pUserData;
	(void)in;
	if (!d->out_ready) {
		d->out_ready = 1;
		nm_ftz();
		nm_set_rt(nm_cb_prio);
		atomic_store(&d->out_tid, nm_tid());
	}
	device_clock(d, 0, frames);
	if (frames > atomic_load_explicit(&d->max_request, memory_order_relaxed)) atomic_store(&d->max_request, frames);
	float *o = out;
	uint32_t ch = d->ro.ch, n = ring_read(&d->ro, o, frames);
	if (n) {
		d->primed = 1;
		if (d->starving) { // come back softly
			uint32_t k = n < 64 ? n : 64;
			for (uint32_t i = 0; i < k; i++)
				for (uint32_t c = 0; c < ch; c++) o[i * ch + c] *= (float)(i + 1) / (float)k;
			d->starving = 0;
		}
	}
	if (n < frames) {
		memset(o + (size_t)n * ch, 0, (size_t)(frames - n) * ch * sizeof(float));
		if (d->primed) {
			if (!d->starving) {
				uint32_t k = n < 64 ? n : 64;
				for (uint32_t i = 0; i < k; i++)
					for (uint32_t c = 0; c < ch; c++) o[(n - 1 - i) * ch + c] *= (float)i / (float)k;
				atomic_fetch_add(&d->underruns, 1);
			}
			d->starving = 1;
		}
		atomic_fetch_add(&d->silence, frames - n);
	}
	d->dev_out += frames;
	sem_post(&d->wake);
}

static void on_capture(ma_device *m, void *out, const void *in, ma_uint32 frames) {
	nm_dev *d = m->pUserData;
	(void)out;
	if (!d->in_ready) {
		d->in_ready = 1;
		nm_ftz();
		nm_set_rt(nm_cb_prio);
		atomic_store(&d->in_tid, nm_tid());
	}
	device_clock(d, 1, frames);
	// a full ring loses audio but never time: the gap is filled with silence
	while (d->pending_lost) {
		uint32_t k = ring_write(&d->ri, NULL, d->pending_lost > 1u << 20 ? 1u << 20 : (uint32_t)d->pending_lost);
		d->pending_lost -= k;
		if (!k) break;
	}
	uint32_t n = d->pending_lost ? 0 : ring_write(&d->ri, in, frames);
	if (n < frames) {
		d->pending_lost += frames - n;
		atomic_fetch_add(&d->lost, frames - n);
		atomic_fetch_add(&d->overruns, 1);
	}
	d->dev_in += frames;
	if (!d->have_out) sem_post(&d->wake);
}

static void on_notify(const ma_device_notification *n) {
	nm_dev *d = n->pDevice->pUserData;
	if (n->type == ma_device_notification_type_stopped) atomic_store(&d->stopped, 1);
	if (n->type == ma_device_notification_type_started) atomic_store(&d->stopped, 0);
	if (n->type == ma_device_notification_type_rerouted) atomic_store(&d->rerouted, 1);
}

// ---- opening ----

static ma_backend to_ma(int b) {
	switch (b) {
	case NM_PULSE: return ma_backend_pulseaudio;
	case NM_JACK: return ma_backend_jack;
	case NM_ALSA: return ma_backend_alsa;
	}
	return ma_backend_null;
}
static int from_ma(ma_backend b) {
	switch (b) {
	case ma_backend_pulseaudio: return NM_PULSE;
	case ma_backend_jack: return NM_JACK;
	case ma_backend_alsa: return NM_ALSA;
	default: return NM_NULL;
	}
}

static ma_result open_ctx(ma_context *ctx, int backend, const char *client) {
	ma_backend b = to_ma(backend);
	ma_context_config c = ma_context_config_init();
	c.threadPriority = ma_thread_priority_normal; // the callbacks raise themselves
	c.pulse.pApplicationName = client ? client : "Noise Machine";
	c.pulse.tryAutoSpawn = MA_FALSE;
	c.jack.pClientName = client ? client : "Noise Machine";
	c.jack.tryStartServer = MA_FALSE;
	c.alsa.useVerboseDeviceEnumeration = MA_FALSE;
	return ma_context_init(&b, 1, &c, ctx);
}

static void set_id(ma_device_id *id, int backend, const char *s) {
	memset(id, 0, sizeof *id);
	if (backend == NM_PULSE) snprintf(id->pulse, sizeof id->pulse, "%s", s);
	else if (backend == NM_ALSA) snprintf(id->alsa, sizeof id->alsa, "%s", s);
}

int nm_backend_ok(int backend) {
	ma_context *c = malloc(sizeof *c);
	int ok = c && open_ctx(c, backend, NULL) == MA_SUCCESS;
	if (ok && backend == NM_JACK) { // the library alone is not enough, a server must run
		ma_device_info *i = malloc(sizeof *i);
		ok = ma_context_get_device_info(c, ma_device_type_playback, NULL, i) == MA_SUCCESS;
		free(i);
	}
	if (ok) ma_context_uninit(c);
	free(c);
	return ok;
}

int nm_list(int backend, int capture, nm_devinfo *out, int max, char *err, int errlen) {
	ma_context *c = malloc(sizeof *c);
	ma_result r = open_ctx(c, backend, NULL);
	if (r != MA_SUCCESS) {
		snprintf(err, errlen, "%s", ma_result_description(r));
		free(c);
		return -1;
	}
	ma_device_info *pi, *ci, *full = malloc(sizeof *full);
	ma_uint32 pn, cn;
	int n = 0;
	r = ma_context_get_devices(c, &pi, &pn, &ci, &cn);
	if (r == MA_SUCCESS) {
		ma_device_info *l = capture ? ci : pi;
		ma_uint32 ln = capture ? cn : pn;
		for (ma_uint32 i = 0; i < ln && n < max; i++) {
			nm_devinfo *o = &out[n++];
			memset(o, 0, sizeof *o);
			snprintf(o->name, sizeof o->name, "%s", l[i].name);
			o->is_default = l[i].isDefault;
			if (backend == NM_PULSE) snprintf(o->id, sizeof o->id, "%s", l[i].id.pulse);
			else if (backend == NM_ALSA) snprintf(o->id, sizeof o->id, "%s", l[i].id.alsa);
			else snprintf(o->id, sizeof o->id, "default");
			if (ma_context_get_device_info(c, capture ? ma_device_type_capture : ma_device_type_playback, &l[i].id, full) == MA_SUCCESS && full->nativeDataFormatCount > 0) {
				for (ma_uint32 k = 0; k < full->nativeDataFormatCount; k++) {
					if ((int)full->nativeDataFormats[k].channels > o->channels) o->channels = (int)full->nativeDataFormats[k].channels;
				}
				o->rate = (int)full->nativeDataFormats[0].sampleRate;
			}
		}
	} else {
		snprintf(err, errlen, "%s", ma_result_description(r));
		n = -1;
	}
	free(full);
	ma_context_uninit(c);
	free(c);
	return n;
}

static ma_result open_dev(nm_dev *d, const nm_config *c, int capture) {
	ma_device_config k = ma_device_config_init(capture ? ma_device_type_capture : ma_device_type_playback);
	const char *name = capture ? c->capture : c->playback;
	int backend = from_ma(d->ctx.backend);
	ma_device_id id;
	k.sampleRate = c->rate;
	k.periodSizeInFrames = c->period;
	k.periods = c->periods;
	k.performanceProfile = ma_performance_profile_low_latency;
	k.noFixedSizedCallback = MA_TRUE;
	k.noPreSilencedOutputBuffer = MA_TRUE;
	k.noClip = MA_FALSE;
	k.dataCallback = capture ? on_capture : on_play;
	k.notificationCallback = on_notify;
	k.pUserData = d;
	k.pulse.pStreamNamePlayback = "Playback";
	k.pulse.pStreamNameCapture = "Recording";
	k.resampling.linear.lpfOrder = 8;
	struct ma_device_config *kp = &k;
	if (name && *name && strcmp(name, "default") != 0 && backend != NM_JACK && backend != NM_NULL) {
		set_id(&id, backend, name);
		if (capture) kp->capture.pDeviceID = &id;
		else kp->playback.pDeviceID = &id;
	}
	ma_share_mode sm = c->exclusive && backend == NM_ALSA ? ma_share_mode_exclusive : ma_share_mode_shared;
	if (capture) {
		k.capture.format = ma_format_f32;
		k.capture.channels = c->in_channels;
		k.capture.channelMixMode = ma_channel_mix_mode_simple;
		k.capture.shareMode = sm;
	} else {
		k.playback.format = ma_format_f32;
		k.playback.channels = c->out_channels;
		k.playback.channelMixMode = ma_channel_mix_mode_simple;
		k.playback.shareMode = sm;
	}
	return ma_device_init(&d->ctx, &k, capture ? &d->in : &d->out);
}

nm_dev *nm_open(const nm_config *c, nm_info *info, char *err, int errlen) {
	nm_dev *d = calloc(1, sizeof *d);
	if (!d) return NULL;
	sem_init(&d->wake, 0, 0);
	ma_result r = open_ctx(&d->ctx, c->backend, c->client);
	if (r != MA_SUCCESS) {
		snprintf(err, errlen, "%s", ma_result_description(r));
		nm_close(d);
		return NULL;
	}
	d->have_ctx = 1;
	if (d->ctx.backend == ma_backend_pulseaudio) {
		void *so = d->ctx.pulse.pulseSO;
		d->ptiming = (void *)ma_dlsym(NULL, so, "pa_stream_get_timing_info");
		d->pupdate = (void *)ma_dlsym(NULL, so, "pa_stream_update_timing_info");
		d->punref = (void *)ma_dlsym(NULL, so, "pa_operation_unref");
	} else if (d->ctx.backend == ma_backend_jack) {
		d->jrange = (void *)ma_dlsym(NULL, d->ctx.jack.jackSO, "jack_port_get_latency_range");
	} else if (d->ctx.backend == ma_backend_alsa) {
		d->adelay = (void *)ma_dlsym(NULL, d->ctx.alsa.asoundSO, "snd_pcm_delay");
	}
	int want_out = !c->playback || strcmp(c->playback, "-") != 0;
	int want_in = c->in_channels > 0 && (!c->capture || strcmp(c->capture, "-") != 0);
	if (want_out) {
		if ((r = open_dev(d, c, 0)) != MA_SUCCESS) {
			snprintf(err, errlen, "output: %s", ma_result_description(r));
			nm_close(d);
			return NULL;
		}
		d->have_out = 1;
		ring_init(&d->ro, c->ring, d->out.playback.channels);
	}
	if (want_in) {
		if ((r = open_dev(d, c, 1)) != MA_SUCCESS) {
			snprintf(err, errlen, "input: %s", ma_result_description(r));
			nm_close(d);
			return NULL;
		}
		d->have_in = 1;
		ring_init(&d->ri, c->ring, d->in.capture.channels);
	}
	memset(info, 0, sizeof *info);
	info->backend = from_ma(d->ctx.backend);
	info->rate = c->rate;
	if (d->have_out) {
		info->has_out = 1;
		info->rate = d->out.sampleRate;
		info->out_channels = d->out.playback.channels;
		info->out_rate = d->out.playback.internalSampleRate;
		info->out_period = d->out.playback.internalPeriodSizeInFrames;
		info->out_periods = d->out.playback.internalPeriods;
		ma_device_get_name(&d->out, ma_device_type_playback, info->out_name, sizeof info->out_name, NULL);
	}
	if (d->have_in) {
		info->has_in = 1;
		info->rate = d->in.sampleRate;
		info->in_channels = d->in.capture.channels;
		info->in_rate = d->in.capture.internalSampleRate;
		info->in_period = d->in.capture.internalPeriodSizeInFrames;
		info->in_periods = d->in.capture.internalPeriods;
		ma_device_get_name(&d->in, ma_device_type_capture, info->in_name, sizeof info->in_name, NULL);
	}
	return d;
}

int nm_start(nm_dev *d) {
	ma_result r = MA_SUCCESS;
	if (d->have_in) r = ma_device_start(&d->in);
	if (r == MA_SUCCESS && d->have_out) r = ma_device_start(&d->out);
	return r;
}

void nm_close(nm_dev *d) {
	if (!d) return;
	if (d->have_out) ma_device_uninit(&d->out);
	if (d->have_in) ma_device_uninit(&d->in);
	if (d->have_ctx) ma_context_uninit(&d->ctx);
	free(d->ro.buf);
	free(d->ri.buf);
	sem_destroy(&d->wake);
	free(d);
}

int nm_wait(nm_dev *d, int ms) {
	if (!sem_wait_ms(&d->wake, ms)) return 0;
	while (sem_trywait(&d->wake) == 0) {}
	return 1;
}
void nm_wake(nm_dev *d) { sem_post(&d->wake); }
uint32_t nm_fill_out(nm_dev *d) { return ring_fill(&d->ro); }
uint32_t nm_fill_in(nm_dev *d) { return d->have_in ? ring_fill(&d->ri) : 0; }
uint32_t nm_write(nm_dev *d, const float *s, uint32_t n) { return ring_write(&d->ro, s, n); }
uint32_t nm_read(nm_dev *d, float *s, uint32_t n) { return d->have_in ? ring_read(&d->ri, s, n) : 0; }
uint32_t nm_clock_out(nm_dev *d, double *z) { return clock_get(&d->co, z); }
uint32_t nm_clock_in(nm_dev *d, double *z) { return clock_get(&d->ci, z); }

void nm_get_stats(nm_dev *d, nm_stats *s) {
	s->played = atomic_load(&d->ro.r);
	s->silence = atomic_load(&d->silence);
	s->captured = atomic_load(&d->ri.w);
	s->lost = atomic_load(&d->lost);
	s->underruns = atomic_load(&d->underruns);
	s->overruns = atomic_load(&d->overruns);
	s->max_request = atomic_load(&d->max_request);
	s->stopped = atomic_load(&d->stopped);
	s->rerouted = atomic_load(&d->rerouted);
	s->out_tid = atomic_load(&d->out_tid);
	s->in_tid = atomic_load(&d->in_tid);
}
