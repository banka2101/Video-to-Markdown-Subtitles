// Code generated from sherpa-onnx v2.0.3 c-api.h. DO NOT EDIT.

package main

type SherpaOnnxFeatureConfig struct {
	sample_rate int32
	feature_dim int32
}

type SherpaOnnxOfflineTransducerModelConfig struct {
	encoder *byte
	decoder *byte
	joiner  *byte
}

type SherpaOnnxOfflineParaformerModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineNemoEncDecCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineWhisperModelConfig struct {
	encoder                   *byte
	decoder                   *byte
	language                  *byte
	task                      *byte
	tail_paddings             int32
	enable_token_timestamps   int32
	enable_segment_timestamps int32
}

type SherpaOnnxOfflineTdnnModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineSenseVoiceModelConfig struct {
	model    *byte
	language *byte
	use_itn  int32
}

type SherpaOnnxOfflineMoonshineModelConfig struct {
	preprocessor     *byte
	encoder          *byte
	uncached_decoder *byte
	cached_decoder   *byte
	merged_decoder   *byte
}

type SherpaOnnxOfflineFireRedAsrModelConfig struct {
	encoder *byte
	decoder *byte
}

type SherpaOnnxOfflineDolphinModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineZipformerCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineCanaryModelConfig struct {
	encoder  *byte
	decoder  *byte
	src_lang *byte
	tgt_lang *byte
	use_pnc  int32
}

type SherpaOnnxOfflineWenetCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineOmnilingualAsrCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineMedAsrCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineFunASRNanoModelConfig struct {
	encoder_adaptor *byte
	llm             *byte
	embedding       *byte
	tokenizer       *byte
	system_prompt   *byte
	user_prompt     *byte
	max_new_tokens  int32
	temperature     float32
	top_p           float32
	seed            int32
	language        *byte
	itn             int32
	hotwords        *byte
}

type SherpaOnnxOfflineFireRedAsrCtcModelConfig struct {
	model *byte
}

type SherpaOnnxOfflineQwen3ASRModelConfig struct {
	conv_frontend  *byte
	encoder        *byte
	decoder        *byte
	tokenizer      *byte
	max_total_len  int32
	max_new_tokens int32
	temperature    float32
	top_p          float32
	seed           int32
	hotwords       *byte
}

type SherpaOnnxOfflineCohereTranscribeModelConfig struct {
	encoder   *byte
	decoder   *byte
	language  *byte
	use_punct int32
	use_itn   int32
}

type SherpaOnnxOfflineModelConfig struct {
	transducer        SherpaOnnxOfflineTransducerModelConfig
	paraformer        SherpaOnnxOfflineParaformerModelConfig
	nemo_ctc          SherpaOnnxOfflineNemoEncDecCtcModelConfig
	whisper           SherpaOnnxOfflineWhisperModelConfig
	tdnn              SherpaOnnxOfflineTdnnModelConfig
	tokens            *byte
	num_threads       int32
	debug             int32
	provider          *byte
	model_type        *byte
	modeling_unit     *byte
	bpe_vocab         *byte
	telespeech_ctc    *byte
	sense_voice       SherpaOnnxOfflineSenseVoiceModelConfig
	moonshine         SherpaOnnxOfflineMoonshineModelConfig
	fire_red_asr      SherpaOnnxOfflineFireRedAsrModelConfig
	dolphin           SherpaOnnxOfflineDolphinModelConfig
	zipformer_ctc     SherpaOnnxOfflineZipformerCtcModelConfig
	canary            SherpaOnnxOfflineCanaryModelConfig
	wenet_ctc         SherpaOnnxOfflineWenetCtcModelConfig
	omnilingual       SherpaOnnxOfflineOmnilingualAsrCtcModelConfig
	medasr            SherpaOnnxOfflineMedAsrCtcModelConfig
	funasr_nano       SherpaOnnxOfflineFunASRNanoModelConfig
	fire_red_asr_ctc  SherpaOnnxOfflineFireRedAsrCtcModelConfig
	qwen3_asr         SherpaOnnxOfflineQwen3ASRModelConfig
	cohere_transcribe SherpaOnnxOfflineCohereTranscribeModelConfig
}

type SherpaOnnxOfflineLMConfig struct {
	model *byte
	scale float32
}

type SherpaOnnxHomophoneReplacerConfig struct {
	dict_dir  *byte
	lexicon   *byte
	rule_fsts *byte
}

type SherpaOnnxOfflineCtcFstDecoderConfig struct {
	graph      *byte
	max_active int32
}

type SherpaOnnxOfflineRecognizerConfig struct {
	feat_config            SherpaOnnxFeatureConfig
	model_config           SherpaOnnxOfflineModelConfig
	lm_config              SherpaOnnxOfflineLMConfig
	decoding_method        *byte
	max_active_paths       int32
	hotwords_file          *byte
	hotwords_score         float32
	rule_fsts              *byte
	rule_fars              *byte
	blank_penalty          float32
	hr                     SherpaOnnxHomophoneReplacerConfig
	ctc_fst_decoder_config SherpaOnnxOfflineCtcFstDecoderConfig
}
