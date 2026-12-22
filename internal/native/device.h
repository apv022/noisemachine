#pragma once
#include <stdint.h>

// Backends, in the order the engine prefers them.
enum { NM_AUTO = 0, NM_PULSE = 1, NM_JACK = 2, NM_ALSA = 3, NM_NULL = 4 };

typedef struct nm_dev nm_dev;

typedef struct {
	int backend;
	const char *playback; // device id, NULL = default, "-" = none
	const char *capture;  // same
	int rate, period, periods;
	int out_channels, in_channels;
	int exclusive;
	int ring; // frames in each ring
	const char *client;
} nm_config;

typedef struct {
	int backend;
	int has_out, has_in;
	int rate;
	int out_channels, in_channels;
	int out_rate, in_rate;       // what the hardware or server runs at
	int out_period, out_periods; // what the backend agreed to
	int in_period, in_periods;
	char out_name[256], in_name[256];
} nm_info;

typedef struct {
	uint64_t played, silence, captured, lost; // frames
	uint64_t underruns, overruns;
	uint32_t max_request;
	int stopped;
	int rerouted;
	int out_tid, in_tid;
} nm_stats;

typedef struct {
	char id[256], name[256];
	int is_default;
	int channels, rate;
} nm_devinfo;

nm_dev *nm_open(const nm_config *c, nm_info *info, char *err, int errlen);
int nm_start(nm_dev *d);
void nm_close(nm_dev *d);

int nm_wait(nm_dev *d, int ms); // 1 when a device period went by
void nm_wake(nm_dev *d);
uint32_t nm_fill_out(nm_dev *d);
uint32_t nm_fill_in(nm_dev *d);
uint32_t nm_write(nm_dev *d, const float *src, uint32_t frames);
uint32_t nm_read(nm_dev *d, float *dst, uint32_t frames);
void nm_get_stats(nm_dev *d, nm_stats *s);
// Stream time of frame 0 in seconds on the monotonic clock: when it is heard
// (out) or was captured (in). Returns the number of the measurement.
uint32_t nm_clock_out(nm_dev *d, double *zero);
uint32_t nm_clock_in(nm_dev *d, double *zero);

int nm_list(int backend, int capture, nm_devinfo *out, int max, char *err, int errlen);
int nm_backend_ok(int backend);

double nm_now(void);
int nm_tid(void);
void nm_ftz(void);
int nm_set_rt(int prio); // errno, 0 = ok
int nm_unset_rt(int tid);
int nm_lock_memory(void); // errno, 0 = ok

typedef struct nm_sem nm_sem;
nm_sem *nm_sem_new(void);
void nm_sem_post(nm_sem *s);
int nm_sem_wait(nm_sem *s, int ms);
void nm_sem_free(nm_sem *s);
