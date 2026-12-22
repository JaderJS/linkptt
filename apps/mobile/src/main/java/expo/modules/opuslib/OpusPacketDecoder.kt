package expo.modules.opuslib

class OpusPacketDecoder(
  sampleRate: Int = 48000,
  channels: Int = 1
) {
  companion object {
    init {
      System.loadLibrary("opuslib-jni")
    }
  }

  private var decoderPtr: Long = 0L

  init {
    if (sampleRate != 48000 || channels != 1) {
      throw AudioStreamException(
        "INVALID_AUDIO_CONFIG",
        "O decoder mobile exige Opus mono a 48 kHz."
      )
    }

    decoderPtr = nativeCreateDecoder(sampleRate, channels)

    if (decoderPtr == 0L) {
      throw AudioStreamException(
        "OPUS_DECODER_ERROR",
        "Falha ao criar decoder Opus."
      )
    }
  }

  @Synchronized
  fun decode(packet: ByteArray): ByteArray {
    if (decoderPtr == 0L) {
      throw AudioStreamException(
        "OPUS_DECODER_ERROR",
        "Decoder Opus já foi encerrado."
      )
    }

    if (packet.isEmpty()) {
      throw AudioStreamException(
        "OPUS_DECODER_ERROR",
        "Pacote Opus vazio."
      )
    }

    return nativeDecodeFrame(decoderPtr, packet)
  }

  @Synchronized
  fun reset() {
    if (decoderPtr == 0L) {
      throw AudioStreamException(
        "OPUS_DECODER_ERROR",
        "Decoder Opus já foi encerrado."
      )
    }

    nativeResetDecoder(decoderPtr)
  }

  @Synchronized
  fun destroy() {
    if (decoderPtr == 0L) return

    nativeDestroyDecoder(decoderPtr)
    decoderPtr = 0L
  }

  private external fun nativeCreateDecoder(
    sampleRate: Int,
    channels: Int
  ): Long

  private external fun nativeDecodeFrame(
    decoderPtr: Long,
    packet: ByteArray
  ): ByteArray

  private external fun nativeResetDecoder(
    decoderPtr: Long
  )

  private external fun nativeDestroyDecoder(
    decoderPtr: Long
  )
}