#include "chd_cdreader.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#include <libchdr/cdrom.h>
#include <libchdr/chd.h>

/* A track as the CHD's metadata describes it, with the frame arithmetic MAME's cdrom.cpp does. */
typedef struct {
  uint32_t number;
  int is_data;
  uint32_t frames;      /* frames stored for the track, its pregap included when it is stored */
  uint32_t pregap;
  uint32_t postgap;
  int pregap_stored;    /* PGTYPE starting with 'V': the pregap frames are in the file */
  uint32_t user_offset; /* where the user data sits inside a 2352-byte frame */
  uint32_t user_size;   /* bytes rcheevos gets per sector: 2048 on data, the raw 2352 on audio */
  uint32_t chd_frame;   /* first stored frame (index 00 when the pregap is stored) */
  uint32_t lba;         /* absolute sector of index 01: what rcheevos calls the first track sector */
  uint32_t lba_frames;  /* logical length */
} chd_track;

typedef struct {
  /* Not a CHD: rcheevos' own reader and its handle. */
  rc_hash_cdreader_t fallback;
  void* inner;
  /* A CHD */
  chd_file* chd;
  chd_track tracks[CD_MAX_TRACKS];
  uint32_t track_count;
  const chd_track* track;
  uint8_t* hunk;
  uint32_t hunk_index;
  uint32_t hunk_bytes;
  uint32_t frame_size; /* CD_FRAME_SIZE on a CD image, 2048 on a DVD one */
  uint32_t frames_per_hunk;
} cd_handle;

#define DVD_SECTOR_SIZE 2048

/* MAME's type strings to the frame layout. Returns 0 on a type not known. */
static int track_layout(const char* type, chd_track* track) {
  track->is_data = 1;
  track->user_size = 2048;
  if (!strcmp(type, "MODE1") || !strcmp(type, "MODE1/2048") || !strcmp(type, "MODE2_FORM1") ||
      !strcmp(type, "MODE2/2048")) {
    track->user_offset = 0;
  } else if (!strcmp(type, "MODE1_RAW") || !strcmp(type, "MODE1/2352")) {
    track->user_offset = 16;
  } else if (!strcmp(type, "MODE2_RAW") || !strcmp(type, "MODE2/2352")) {
    track->user_offset = 24;
  } else if (!strcmp(type, "MODE2") || !strcmp(type, "MODE2/2336") || !strcmp(type, "MODE2_FORM_MIX")) {
    track->user_offset = 8;
  } else if (!strcmp(type, "MODE2_FORM2") || !strcmp(type, "MODE2/2324")) {
    track->user_offset = 0;
    track->user_size = 2324;
  } else if (!strcmp(type, "AUDIO")) {
    track->is_data = 0;
    track->user_offset = 0;
    track->user_size = CD_MAX_SECTOR_DATA;
  } else {
    return 0;
  }
  return 1;
}

static int read_metadata(chd_file* chd, uint32_t tag, uint32_t index, char* out, uint32_t size) {
  uint32_t len = 0;
  memset(out, 0, size);
  if (chd_get_metadata(chd, tag, index, out, size - 1, &len, NULL, NULL) != CHDERR_NONE)
    return 0;
  out[size - 1] = '\0';
  return 1;
}

/* Reads the track list the way MAME's cdrom.cpp does: CHTR, then CHT2, then the GD-ROM tags. */
static int read_toc(cd_handle* handle) {
  char text[256];
  uint32_t log_offset = 0, chd_offset = 0;
  for (uint32_t index = 0; index < CD_MAX_TRACKS; ++index) {
    int number = 0, frames = 0, pregap = 0, postgap = 0, pad = 0;
    /* libchdr's formats read the words with a bare %s: each field gets room for the whole text, so a crafted CHD
     * cannot write past it. */
    char type[sizeof(text)] = "", subtype[sizeof(text)] = "", pgtype[sizeof(text)] = "", pgsub[sizeof(text)] = "";
    if (read_metadata(handle->chd, CDROM_TRACK_METADATA_TAG, index, text, sizeof(text))) {
      if (sscanf(text, CDROM_TRACK_METADATA_FORMAT, &number, type, subtype, &frames) != 4)
        return 0;
    } else if (read_metadata(handle->chd, CDROM_TRACK_METADATA2_TAG, index, text, sizeof(text))) {
      if (sscanf(text, CDROM_TRACK_METADATA2_FORMAT, &number, type, subtype, &frames, &pregap, pgtype, pgsub,
                 &postgap) != 8)
        return 0;
    } else if (read_metadata(handle->chd, GDROM_OLD_METADATA_TAG, index, text, sizeof(text)) ||
               read_metadata(handle->chd, GDROM_TRACK_METADATA_TAG, index, text, sizeof(text))) {
      if (sscanf(text, GDROM_TRACK_METADATA_FORMAT, &number, type, subtype, &frames, &pad, &pregap, pgtype, pgsub,
                 &postgap) != 9)
        return 0;
    } else {
      break;
    }
    if (number <= 0 || number > CD_MAX_TRACKS || frames < 0 || pregap < 0 || postgap < 0)
      return 0;

    chd_track* track = &handle->tracks[handle->track_count];
    memset(track, 0, sizeof(*track));
    if (!track_layout(type, track))
      return 0;
    track->number = (uint32_t)number;
    track->frames = (uint32_t)frames;
    track->pregap = (uint32_t)pregap;
    track->postgap = (uint32_t)postgap;
    track->pregap_stored = pregap > 0 && pgtype[0] == 'V';
    if (track->pregap_stored && track->pregap > track->frames)
      return 0;

    /* A pregap that is not in the file still takes sectors on the disc, so it moves the track's first sector along;
     * a stored one is part of the track's frames and index 01 sits past it. */
    if (!track->pregap_stored)
      log_offset += track->pregap;
    track->chd_frame = chd_offset;
    track->lba = log_offset + (track->pregap_stored ? track->pregap : 0);
    track->lba_frames = track->frames - (track->pregap_stored ? track->pregap : 0);

    log_offset += track->frames + track->postgap;
    /* chdman pads every track out to a multiple of four frames in the file. */
    chd_offset += (track->frames + CD_TRACK_PADDING - 1) / CD_TRACK_PADDING * CD_TRACK_PADDING;
    handle->track_count++;
  }
  return handle->track_count > 0;
}

static const chd_track* choose_track(const cd_handle* handle, uint32_t wanted) {
  const chd_track* chosen = NULL;
  if (wanted == 0)
    wanted = RC_HASH_CDTRACK_LARGEST;
  for (uint32_t i = 0; i < handle->track_count; ++i) {
    const chd_track* track = &handle->tracks[i];
    switch (wanted) {
      case RC_HASH_CDTRACK_FIRST_DATA:
        if (track->is_data)
          return track;
        break;
      case RC_HASH_CDTRACK_LAST:
        chosen = track;
        break;
      case RC_HASH_CDTRACK_LARGEST:
        /* The largest data track; only a disc with none at all falls back to its largest track. */
        if (!chosen || (track->is_data && !chosen->is_data) ||
            (track->is_data == chosen->is_data && track->lba_frames > chosen->lba_frames))
          chosen = track;
        break;
      case RC_HASH_CDTRACK_FIRST_OF_SECOND_SESSION:
        return NULL;
      default:
        if (track->number == wanted)
          return track;
        break;
    }
  }
  return chosen;
}

static void close_handle(cd_handle* handle) {
  if (handle->chd)
    chd_close(handle->chd);
  free(handle->hunk);
  free(handle);
}

/* A CHD is a .chd file starting with its magic; anything else goes to rcheevos' own reader. */
static int is_chd(const char* path) {
  size_t len = strlen(path);
  char magic[8];
  FILE* file;
  int result;
  if (len < 4 || strcasecmp(path + len - 4, ".chd") != 0)
    return 0;
  file = fopen(path, "rb");
  if (!file)
    return 0;
  result = fread(magic, 1, sizeof(magic), file) == sizeof(magic) && memcmp(magic, "MComprHD", 8) == 0;
  fclose(file);
  return result;
}

static void* open_track(const char* path, uint32_t track, const rc_hash_iterator_t* iterator) {
  cd_handle* handle = (cd_handle*)calloc(1, sizeof(*handle));
  const chd_header* header;
  if (!handle)
    return NULL;

  if (!is_chd(path)) {
    rc_hash_get_default_cdreader(&handle->fallback);
    handle->inner = handle->fallback.open_track_iterator(path, track, iterator);
    if (!handle->inner) {
      free(handle);
      return NULL;
    }
    return handle;
  }

  if (chd_open(path, CHD_OPEN_READ, NULL, &handle->chd) != CHDERR_NONE) {
    handle->chd = NULL;
    close_handle(handle);
    return NULL;
  }
  header = chd_get_header(handle->chd);
  if (!header || header->hunkbytes == 0) {
    close_handle(handle);
    return NULL;
  }
  if (header->hunkbytes % CD_FRAME_SIZE == 0 && read_toc(handle)) {
    handle->frame_size = CD_FRAME_SIZE;
  } else if (header->hunkbytes % DVD_SECTOR_SIZE == 0 && handle->track_count == 0) {
    /* A DVD image (chdman createdvd: PSP, PS2) has no track metadata: it is one run of 2048-byte sectors from
     * LBA 0, the single data track rcheevos asks for. */
    chd_track* only = &handle->tracks[0];
    memset(only, 0, sizeof(*only));
    only->number = 1;
    only->is_data = 1;
    only->user_size = DVD_SECTOR_SIZE;
    only->frames = (uint32_t)(header->logicalbytes / DVD_SECTOR_SIZE);
    only->lba_frames = only->frames;
    handle->track_count = 1;
    handle->frame_size = DVD_SECTOR_SIZE;
  } else {
    close_handle(handle);
    return NULL;
  }
  handle->hunk_bytes = header->hunkbytes;
  handle->frames_per_hunk = header->hunkbytes / handle->frame_size;
  handle->hunk_index = (uint32_t)-1;
  handle->hunk = (uint8_t*)malloc(handle->hunk_bytes);
  handle->track = choose_track(handle, track);
  if (!handle->hunk || !handle->track) {
    close_handle(handle);
    return NULL;
  }
  return handle;
}

/* One hunk is kept decoded: rcheevos walks a directory sector by sector, and a hunk holds several. */
static const uint8_t* frame_at(cd_handle* handle, uint32_t frame) {
  uint32_t hunk = frame / handle->frames_per_hunk;
  if (hunk >= chd_get_header(handle->chd)->totalhunks)
    return NULL;
  if (hunk != handle->hunk_index) {
    if (chd_read(handle->chd, hunk, handle->hunk) != CHDERR_NONE) {
      handle->hunk_index = (uint32_t)-1;
      return NULL;
    }
    handle->hunk_index = hunk;
  }
  return handle->hunk + (frame % handle->frames_per_hunk) * handle->frame_size;
}

static size_t read_sector(void* track_handle, uint32_t sector, void* buffer, size_t requested) {
  cd_handle* handle = (cd_handle*)track_handle;
  const chd_track* track;
  uint8_t* out = (uint8_t*)buffer;
  size_t total = 0;
  if (!handle)
    return 0;
  if (handle->inner)
    return handle->fallback.read_sector(handle->inner, sector, buffer, requested);

  track = handle->track;
  while (requested > 0) {
    /* Only this track answers, as rcheevos' own reader only has the track's file: a sector past its end reads
     * short, which is how rc_hash_dreamcast learns the boot file lives in the last data track and reopens that
     * one. Serving it from here would walk over the padding between tracks and hash the wrong bytes (measured in
     * Blip on a GD-ROM whose 1ST_READ.BIN sits in track 19). */
    uint32_t frame;
    const uint8_t* data;
    size_t chunk;
    if (sector < track->lba || sector >= track->lba + track->lba_frames)
      break;
    frame = track->chd_frame + (sector - track->lba) + (track->pregap_stored ? track->pregap : 0);
    data = frame_at(handle, frame);
    if (!data)
      break;
    chunk = requested < track->user_size ? requested : track->user_size;
    memcpy(out + total, data + track->user_offset, chunk);
    total += chunk;
    requested -= chunk;
    ++sector;
  }
  return total;
}

static void close_track(void* track_handle) {
  cd_handle* handle = (cd_handle*)track_handle;
  if (!handle)
    return;
  if (handle->inner) {
    handle->fallback.close_track(handle->inner);
    free(handle);
    return;
  }
  close_handle(handle);
}

static uint32_t first_track_sector(void* track_handle) {
  cd_handle* handle = (cd_handle*)track_handle;
  if (!handle)
    return 0;
  if (handle->inner)
    return handle->fallback.first_track_sector(handle->inner);
  return handle->track->lba;
}

void armcade_chd_cdreader(rc_hash_cdreader_t* reader) {
  reader->open_track = NULL;
  reader->open_track_iterator = open_track;
  reader->read_sector = read_sector;
  reader->close_track = close_track;
  reader->first_track_sector = first_track_sector;
}
