/* dr_mp3_h begin */
#ifndef drmp3_h
#define drmp3_h
#ifdef __cplusplus
extern "C" {
#endif
#define DRMP3_STRINGIFY(x)      #x
#define DRMP3_XSTRINGIFY(x)     DRMP3_STRINGIFY(x)
#define DRMP3_VERSION_MAJOR     0
#define DRMP3_VERSION_MINOR     7
#define DRMP3_VERSION_REVISION  4
#define DRMP3_VERSION_STRING    DRMP3_XSTRINGIFY(DRMP3_VERSION_MAJOR) "." DRMP3_XSTRINGIFY(DRMP3_VERSION_MINOR) "." DRMP3_XSTRINGIFY(DRMP3_VERSION_REVISION)
#include <stddef.h>
#define DRMP3_MAX_PCM_FRAMES_PER_MP3_FRAME  1152
#define DRMP3_MAX_SAMPLES_PER_FRAME         (DRMP3_MAX_PCM_FRAMES_PER_MP3_FRAME*2)
MA_API void drmp3_version(ma_uint32* pMajor, ma_uint32* pMinor, ma_uint32* pRevision);
MA_API const char* drmp3_version_string(void);
#define DRMP3_MAX_BITRESERVOIR_BYTES      511
#define DRMP3_MAX_FREE_FORMAT_FRAME_SIZE  2304
#define DRMP3_MAX_L3_FRAME_PAYLOAD_BYTES  DRMP3_MAX_FREE_FORMAT_FRAME_SIZE
typedef struct
{
    int frame_bytes;
    int channels;
    int sample_rate;
    int layer;
    int bitrate_kbps;
} drmp3dec_frame_info;
typedef struct
{
    const ma_uint8 *buf;
    int pos, limit;
} drmp3_bs;
typedef struct
{
    const ma_uint8 *sfbtab;
    ma_uint16 part_23_length, big_values, scalefac_compress;
    ma_uint8 global_gain, block_type, mixed_block_flag, n_long_sfb, n_short_sfb;
    ma_uint8 table_select[3], region_count[3], subblock_gain[3];
    ma_uint8 preflag, scalefac_scale, count1_table, scfsi;
} drmp3_L3_gr_info;
typedef struct
{
    drmp3_bs bs;
    ma_uint8 maindata[DRMP3_MAX_BITRESERVOIR_BYTES + DRMP3_MAX_L3_FRAME_PAYLOAD_BYTES];
    drmp3_L3_gr_info gr_info[4];
    float grbuf[2][576], scf[40], syn[18 + 15][2*32];
    ma_uint8 ist_pos[2][39];
} drmp3dec_scratch;
typedef struct
{
    float mdct_overlap[2][9*32], qmf_state[15*2*32];
    int reserv, free_format_bytes;
    ma_uint8 header[4], reserv_buf[511];
    drmp3dec_scratch scratch;
} drmp3dec;
MA_API void drmp3dec_init(drmp3dec *dec);
MA_API int drmp3dec_decode_frame(drmp3dec *dec, const ma_uint8 *mp3, int mp3_bytes, void *pcm, drmp3dec_frame_info *info);
MA_API void drmp3dec_f32_to_s16(const float *in, ma_int16 *out, size_t num_samples);
typedef enum
{
    DRMP3_SEEK_SET,
    DRMP3_SEEK_CUR,
    DRMP3_SEEK_END
} drmp3_seek_origin;
typedef struct
{
    ma_uint64 seekPosInBytes;
    ma_uint64 pcmFrameIndex;
    ma_uint16 mp3FramesToDiscard;
    ma_uint16 pcmFramesToDiscard;
} drmp3_seek_point;
typedef enum
{
    DRMP3_METADATA_TYPE_ID3V1,
    DRMP3_METADATA_TYPE_ID3V2,
    DRMP3_METADATA_TYPE_APE,
    DRMP3_METADATA_TYPE_XING,
    DRMP3_METADATA_TYPE_VBRI
} drmp3_metadata_type;
typedef struct
{
    drmp3_metadata_type type;
    const void* pRawData;
    size_t rawDataSize;
} drmp3_metadata;
typedef size_t (* drmp3_read_proc)(void* pUserData, void* pBufferOut, size_t bytesToRead);
typedef ma_bool32 (* drmp3_seek_proc)(void* pUserData, int offset, drmp3_seek_origin origin);
typedef ma_bool32 (* drmp3_tell_proc)(void* pUserData, ma_int64* pCursor);
typedef void (* drmp3_meta_proc)(void* pUserData, const drmp3_metadata* pMetadata);
typedef struct
{
    ma_uint32 channels;
    ma_uint32 sampleRate;
} drmp3_config;
typedef struct
{
    drmp3dec decoder;
    ma_uint32 channels;
    ma_uint32 sampleRate;
    drmp3_read_proc onRead;
    drmp3_seek_proc onSeek;
    drmp3_meta_proc onMeta;
    void* pUserData;
    void* pUserDataMeta;
    ma_allocation_callbacks allocationCallbacks;
    ma_uint32 mp3FrameChannels;
    ma_uint32 mp3FrameSampleRate;
    ma_uint32 pcmFramesConsumedInMP3Frame;
    ma_uint32 pcmFramesRemainingInMP3Frame;
    ma_uint8 pcmFrames[sizeof(float)*DRMP3_MAX_SAMPLES_PER_FRAME];
    ma_uint64 currentPCMFrame;
    ma_uint64 streamCursor;
    ma_uint64 streamLength;
    ma_uint64 streamStartOffset;
    drmp3_seek_point* pSeekPoints;
    ma_uint32 seekPointCount;
    ma_uint32 delayInPCMFrames;
    ma_uint32 paddingInPCMFrames;
    ma_uint32 mp3FramesSkipped;
    ma_uint64 totalPCMFrameCount;
    ma_bool32 isVBR;
    ma_bool32 isCBR;
    size_t dataSize;
    size_t dataCapacity;
    size_t dataConsumed;
    ma_uint8* pData;
    ma_bool32 atEnd;
    struct
    {
        const ma_uint8* pData;
        size_t dataSize;
        size_t currentReadPos;
    } memory;
} drmp3;
MA_API ma_bool32 drmp3_init(drmp3* pMP3, drmp3_read_proc onRead, drmp3_seek_proc onSeek, drmp3_tell_proc onTell, drmp3_meta_proc onMeta, void* pUserData, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_bool32 drmp3_init_memory_with_metadata(drmp3* pMP3, const void* pData, size_t dataSize, drmp3_meta_proc onMeta, void* pUserDataMeta, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_bool32 drmp3_init_memory(drmp3* pMP3, const void* pData, size_t dataSize, const ma_allocation_callbacks* pAllocationCallbacks);
#ifndef DRMP3_NO_STDIO
MA_API ma_bool32 drmp3_init_file_with_metadata(drmp3* pMP3, const char* pFilePath, drmp3_meta_proc onMeta, void* pUserDataMeta, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_bool32 drmp3_init_file_with_metadata_w(drmp3* pMP3, const wchar_t* pFilePath, drmp3_meta_proc onMeta, void* pUserDataMeta, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_bool32 drmp3_init_file(drmp3* pMP3, const char* pFilePath, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_bool32 drmp3_init_file_w(drmp3* pMP3, const wchar_t* pFilePath, const ma_allocation_callbacks* pAllocationCallbacks);
#endif
MA_API void drmp3_uninit(drmp3* pMP3);
MA_API ma_uint64 drmp3_read_pcm_frames_f32(drmp3* pMP3, ma_uint64 framesToRead, float* pBufferOut);
MA_API ma_uint64 drmp3_read_pcm_frames_s16(drmp3* pMP3, ma_uint64 framesToRead, ma_int16* pBufferOut);
MA_API ma_bool32 drmp3_seek_to_pcm_frame(drmp3* pMP3, ma_uint64 frameIndex);
MA_API ma_uint64 drmp3_get_pcm_frame_count(drmp3* pMP3);
MA_API ma_uint64 drmp3_get_mp3_frame_count(drmp3* pMP3);
MA_API ma_bool32 drmp3_get_mp3_and_pcm_frame_count(drmp3* pMP3, ma_uint64* pMP3FrameCount, ma_uint64* pPCMFrameCount);
MA_API ma_bool32 drmp3_calculate_seek_points(drmp3* pMP3, ma_uint32* pSeekPointCount, drmp3_seek_point* pSeekPoints);
MA_API ma_bool32 drmp3_bind_seek_table(drmp3* pMP3, ma_uint32 seekPointCount, drmp3_seek_point* pSeekPoints);
MA_API float* drmp3_open_and_read_pcm_frames_f32(drmp3_read_proc onRead, drmp3_seek_proc onSeek, drmp3_tell_proc onTell, void* pUserData, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_int16* drmp3_open_and_read_pcm_frames_s16(drmp3_read_proc onRead, drmp3_seek_proc onSeek, drmp3_tell_proc onTell, void* pUserData, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API float* drmp3_open_memory_and_read_pcm_frames_f32(const void* pData, size_t dataSize, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_int16* drmp3_open_memory_and_read_pcm_frames_s16(const void* pData, size_t dataSize, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
#ifndef DRMP3_NO_STDIO
MA_API float* drmp3_open_file_and_read_pcm_frames_f32(const char* filePath, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API ma_int16* drmp3_open_file_and_read_pcm_frames_s16(const char* filePath, drmp3_config* pConfig, ma_uint64* pTotalFrameCount, const ma_allocation_callbacks* pAllocationCallbacks);
#endif
MA_API void* drmp3_malloc(size_t sz, const ma_allocation_callbacks* pAllocationCallbacks);
MA_API void drmp3_free(void* p, const ma_allocation_callbacks* pAllocationCallbacks);
#ifdef __cplusplus
}
#endif
#endif
/* dr_mp3_h end */
