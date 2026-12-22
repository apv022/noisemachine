/* Gives dr_mp3 (taken from miniaudio, prefix changed) the few names it
 * expects from the rest of miniaudio, and keeps everything private. */
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include "mp3dec.h"

typedef uint8_t ma_uint8;
typedef int16_t ma_int16;
typedef uint16_t ma_uint16;
typedef int32_t ma_int32;
typedef uint32_t ma_uint32;
typedef int64_t ma_int64;
typedef uint64_t ma_uint64;
typedef uint32_t ma_bool32;
typedef struct {
	void *pUserData;
	void *(*onMalloc)(size_t sz, void *pUserData);
	void *(*onRealloc)(void *p, size_t sz, void *pUserData);
	void (*onFree)(void *p, void *pUserData);
} ma_allocation_callbacks;
#define MA_TRUE 1
#define MA_FALSE 0
#define MA_SIZE_MAX SIZE_MAX
#define MA_UINT64_MAX UINT64_MAX
#define MA_INLINE inline
#define MA_API static __attribute__((unused))
#define DRMP3_NO_STDIO

#include "dr_mp3.h"
#include "dr_mp3_impl.h"

struct nm_mp3 { drmp3 d; };

nm_mp3 *nm_mp3_open(const void *data, size_t size) {
	nm_mp3 *p = calloc(1, sizeof *p);
	if (!p) return NULL;
	if (!drmp3_init_memory(&p->d, data, size, NULL) || p->d.channels < 1 || p->d.channels > 2) {
		free(p);
		return NULL;
	}
	return p;
}
int nm_mp3_channels(const nm_mp3 *p) { return (int)p->d.channels; }
int nm_mp3_rate(const nm_mp3 *p) { return (int)p->d.sampleRate; }
size_t nm_mp3_read(nm_mp3 *p, size_t frames, float *out) { return (size_t)drmp3_read_pcm_frames_f32(&p->d, frames, out); }
void nm_mp3_close(nm_mp3 *p) { drmp3_uninit(&p->d); free(p); }
