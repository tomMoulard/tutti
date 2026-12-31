package ondevice

import (
	"fmt"
	"slices"
)

// The engine is Bergamot, at the version of Firefox 141. The models are the ones
// that Mozilla publishes for Firefox on a phone, because they need the least
// memory. All have the Mozilla Public License 2.0, which goes to each device
// together with the engine.
const (
	bergamotLicense = "https://raw.githubusercontent.com/mozilla/translations/eea6e5a80aa4ddd86d9cc35ce9a65b79aa3ab96d/LICENSE"
	bergamotScript  = "https://raw.githubusercontent.com/mozilla-firefox/firefox/48d55cf7ec80093903e2ef7f58b61a84a22ef716/toolkit/components/translations/bergamot-translator/bergamot-translator.js"
	bergamotProgram = "https://firefox-settings-attachments.cdn.mozilla.net/main-workspace/translations-wasm/05082c31-aee8-4249-9e01-c1865afd7520.wasm"
	pairs           = "https://storage.googleapis.com/moz-fx-translations-data--303e-prod-translations-data/models/"
)

// Translation are the files that translate a message. Each language has one pair
// from English and one into English, and all the other pairs go through English.
// The list of the client in languages.ts has the same languages.
var Translation = slices.Concat(
	[]File{
		{Name: "bergamot-LICENSE", URL: bergamotLicense, Bytes: 16725, Sum: "1f256ecad192880510e84ad60474eab7589218784b9a50bc7ceee34c2b91f1d5"},
		{Name: "bergamot-translator.js", URL: bergamotScript, Bytes: 100187, Sum: "faff1ef6285b0d26f01787776fd49299dfb756ecb9688aa990c250e66797b47d"},
		{Name: "bergamot-translator.wasm", URL: bergamotProgram, Bytes: 4960506, Sum: "a3a89d9ad0a4ed8f27bf3e403701b23f5709816f6376438503f2fa5b0182c2dc"},
	},
	pair("fr", "en", "retrain_hr_EFgIftH_RrCyzl5gjemVNg",
		content{23175075, "06b1eeedd3944260d00a393d12ec7192490c5b7c930b97212faf4d5f5c90a2ee"},
		content{2649934, "395aa7767220e1bcfc085f2b2787ff98005d0075e55451f1e0832885e3d9642a"},
		content{409706, "8d15b219ffd32327b4cabf0d94a05a4fecb8923a4f386badbcbe5e86ede453a7"},
	),
	pair("en", "fr", "retrain_hr_NLIxDbE1TBGyOTI-zwZagw",
		content{23045432, "22cdaf3dc9a1da6e5818b5576737182467f3cd97e6fd6f94e4273eb7b56d1e3f"},
		content{2297334, "055987f0b585b61c4914fb4469e2392fda0b25d3f7784275974f920e7b631997"},
		content{409706, "5dcadaad8191fb4eb7677bce07098a20221dec95976a4db796f3a17cc82b4541"},
	),
	pair("de", "en", "retrain_hr2_WZOW24i4QJmIib61LeHfwg",
		content{22403755, "38b245bcfc23f6d61fd98a187436ea1320a38f41896df411b103df3e83f51681"},
		content{2626658, "231e9caf62e0e867775d5f4c1f4cfae21e37c70d9bf2bd628fa468aeeb2ba869"},
		content{413879, "88dcd7fdbf20dc60837ce837244d0d55b20f7079f2cbd2ba8e63530632028310"},
	),
	pair("en", "de", "retrain_hr_fix_names_SCgGhxUPQ2WAECHLRtzrMg",
		content{22992073, "e3a74458faba3ab2752ed8355c5e3979f13395279c8fc1bd3f54a3c2316e4975"},
		content{2314750, "0370d79cda6fed5dfa8f9b2a0009459bd2766893825bb5b8b5114169d18da6c4"},
		content{413879, "3b2ddbfac73f994f151a8994447d6b3d41ab0d3435da56f79c233f34d03e45c2"},
	),
	pair("es", "en", "retrain_hr_HbNjJ60BTwmVTbhfFxuduA",
		content{23288494, "54247f1e057180bca1d404dfd5c12836f65bc96cef7af98e59e55acb8bd093b1"},
		content{2543246, "3d7856bfa3b12804bdc80f12fd828fd9062c462113ab73fbf87c5c3b68420813"},
		content{409312, "1658b529b8858cf2e1e8cef2c4e2d69654d77b5f714ac52205864b336dfeb3ee"},
	),
	pair("en", "es", "retrain_hr_fix_names_CUAEXUHoQum_cFqh-ZAryw",
		content{22698792, "fe4025fde24a4d5f80533cfb7acd53d0eb7f194dfc2d8f427f0d4563cfb6ac06"},
		content{2265250, "37a067966f28ff0ba430fddb7412bc5b07afa2cd2fd5a46d9ad74045a1a06380"},
		content{409312, "ae2760c04bc6eb5362b16e5c2f145c376bb04bac421c33ba3c0766805e6f03b3"},
	),
	pair("it", "en", "retrain_hr_d1nPDwVeSD6t-HdtWA4xNg",
		content{23301774, "0bc7221c2730723ac4477e8aa1d1d5bd0b9c3450cb8d006a6f86fe5da9129c27"},
		content{2532929, "504877085b31edfa3d31a1918a9a42c20fcbf85ff018caf46c54641db5538e62"},
		content{407598, "df05fae498f519a828eb388cd08ec1b7205a8bcaf2405a5feb9f5e30c49a0977"},
	),
	pair("en", "it", "retrain_hr_fix_names_GPSr_u8PSmC9fOx1ZDCHoA",
		content{23892889, "cfff470e9f29e27132723589a8bc985648f92773410e5f6fc43293d9e19f97f1"},
		content{2209348, "cd7ef06c0b872c15286a9796f105eb62693f14665490546ac70ce1c6c8f16d47"},
		content{407598, "8f99a6f493bf7e1a03fbba19928d7dc7bf9a1b7938238467f3e80a58c0d50485"},
	),
	pair("pt", "en", "retrain_hr_drxrs5bGSsOWvfK9lyZISw",
		content{22700409, "f2d2bb46d452cef561d35504bd198fa6c6ffc47187ee987406a2ac05d9c3935f"},
		content{2487847, "b31185389533a97177cbf68ea756b78bfbaa24d31a865d72c6ed203fa414b2f6"},
		content{408686, "28c9eb4fb13f8eb661f6bb098560a1bf368d25ff890275028ea9d4f3f97b0416"},
	),
	pair("en", "pt", "retrain_hr_fix_names_Vnb0RUXTTd67hR-oLHM3eg",
		content{23340019, "afb5ae08a2e40b622cd191584cca1df00721fea43de85cec74191fc180370f08"},
		content{2117608, "265cff4ca31d3fc95628181de98cf668868b44903d69680284dc456aa4191545"},
		content{408686, "c2fbaf26f10563c77fa95cca465ad3666f61dd08bfaef5bb170abd582901f389"},
	),
	pair("nl", "en", "retrain_hr_JbTCb42HREGvK8d6aOCjFQ",
		content{22647743, "ed02d0f965fa78335a7ef326337267c04c5c444a7261ab4cdeb82fcfbb67d617"},
		content{2616098, "ddc7811550e820a081353556f5b5bfdc907251a20850e945bfc887bcd28f8c56"},
		content{410222, "12c2bb8bf4d7b39cba7dc1b3eb16232ea29f1325e963eb9a29d7cc886c306599"},
	),
	pair("en", "nl", "retrain_hr_fix_names_fR8XhBiBQniIbi4I_ebJ2Q",
		content{23386633, "a1ab24477ca1289e123e9a2817434f99b47b9b5e461ec65ad273f3dd394814a2"},
		content{2155034, "b95c612e69270142c352589b4082b936810ec02ab7842c2a573bab6441709d06"},
		content{410222, "0b12be4ccd0ee5182ad7e8ecd3254eece806ae183bece90fa625ceae7c851f80"},
	),
	pair("ar", "en", "retrain_base-memory_X9fDxFreTOCslPKzb1CXTg",
		content{23224456, "31e032a402a8463a1e19c8e355529f73c0732926b22b1eadc8bade39ecc23a80"},
		content{2259861, "59335a02934f19f5e9bf171de9db8b73b5e95a69dce03a7d2fe6e9e43e3f849e"},
		content{416700, "c379c52857c2f0886ae52a255ac770e5992524782ee20bb0966deca079e9595f"},
	),
	pair("en", "ar", "retrain_base-memory_G3CmhwG_TZext3cys-udHg",
		content{22857819, "88e85e33403cda6b1a529f32dc30c0977a4234285d6f8340e0d630da21b176e5"},
		content{1639219, "b7466406d7f5e0c493bc65dc7de221aa3e6cd7f95c6fc7dd1e73759520c937ac"},
		content{418930, "3a4b9e81c0f73ef8ed02c254b3ae99d64f8265afa54a6b838a0870bb4f9d0369"},
	),
	pair("zh", "en", "cjk_retrain_base-memory_cNY_yaJCStGwnTeXgW8A5w",
		content{32726806, "c430e24baad44b8e4f725458e2454aec8a760faefbd0a4592c80f114b051f692"},
		content{4822158, "216b4f87e61c89741114fa36b3cf01fb1e3a32cf0eb97bf1cb2f992951e8691b"},
		content{738862, "244ac04cd4e2126852fc6f697b2aa1e04acad4492c5ec8b37453974f33f88183"},
	),
	pair("en", "zh", "llmaat_finetune10M_qe8_f2_ByQcSxGXQRqGi-UTxYE43g",
		content{33375922, "7f255403b3bb2502f08ac4d5ca397a8a5a13f899d2f2e987a4934e089d241d16"},
		content{2536039, "806f75821c0b838f4a8f4afe5bab3db8289cb7e5187753ba04c3bceadd75687a"},
		content{407784, "7846e3c236388390f4e5d321f8413d67f34c1bab5f066165eeb673bfd07607cc"},
		content{425748, "4d641ce165b1f8478ee2ffb5149d2d46fab3779dc8fa1e9b97f9af1d2206c091"},
	),
	pair("ja", "en", "cjk_retrain_base-memory_NLRJLD_pQFyrvgKtbie2nA",
		content{32577435, "ae56ffbb5556d8e4240b2f208a7c7a2449a4b627ac9d673981ed29eaadaab79d"},
		content{4819610, "438152f5ccd982edb43e88ef51305e3ae7c7b66ee5c20a8fa425e9f1822f9b9b"},
		content{746616, "12d693f5055525d5cc1e133c8c1b8ed787c77b9bb797400d9a14382ac69c1236"},
	),
	pair("en", "ja", "llmaat_finetune10M_qe8_f2_ApiGGQIwTKuF9i_k3n9Q2Q",
		content{33052218, "99fc8fc120189930beadacb2eef4b049d0794ac6132d1266340e457c95730368"},
		content{2341409, "7966382f7a9ba15993c67721526921d8901caa0f8add56eff04e4bb327d57c11"},
		content{404352, "12d8ffc83fc0bb61494d95701f6a298bbad5c999a043d4a48a1c1bd61e092167"},
		content{431278, "be7fec234b5fc94616276ee6cca69f3a8cbfa6762fdf278dfc6b11eaf669cc48"},
	),
	pair("ko", "en", "cjk_retrain_base-memory_QgYNtG3BTzKBFSV1wl06Pg",
		content{32152814, "1fa9af76c6a954fce14243d698c02edea38b74b1f3d149ca6a4d7f8f88ba1b92"},
		content{4381854, "92d595d9e7cab334cf4560c4f66d0439bc4b9aeb644852f4eb280ccaf9aed587"},
		content{706864, "3b17fba7f58bde82f4ebd7ea0f51fa96fc22c8c5c20a4e905e0498f6da0ca46c"},
	),
	pair("en", "ko", "cjk_retrain_base-memory_GP50C3MpQ9apCWZOW-f3PA",
		content{33738001, "91ebb959edc11b6ff63d28b5e237106047673e5be2dfec99169352fd98f0f1be"},
		content{3471311, "062ceb1b1173f81c5ece40fb45affb5b7cbd8eaaf295e5744647d0e94b04beef"},
		content{402480, "2227e5841e4376a3de47010a22f77762d9259c7459959744f2505721b93134a3"},
		content{412614, "676f821c4e0bab2f6b5af0e38fffdb7c053ad74ffa5a3e822e55fd2370af4008"},
	),
	pair("pl", "en", "retrain_hr_HLLa6ZwsSomB0kyBr7Iz6w",
		content{22630393, "7f37aa5e065581c02fbd5fd4f3862a714944e223055edafe23095a68f3a49a76"},
		content{2489764, "7ad8ce0f56b7537a82e7e522a48ea440395a909c547621934cf70daa1c543c36"},
		content{413194, "90f3d5a707eb8b221ab4139de6146e4741ab3196fbadf4562b03d727a0f8b822"},
	),
	pair("en", "pl", "retrain_hr_fix_names_YmTlfuUsSKCbUp75UXaUuw",
		content{22577447, "80b549e5f4d1d1db3f66f850c71683c9449a259e6eac2abe3b8f04f0781088ed"},
		content{1874327, "6e7cbf38d9298877d9631a33a7bd3608326ba169be9a0fe9c7b2ee0c6c7e6d59"},
		content{413194, "13b8f1dc8bf7a29d052008d78aa4429b1311f8fd0fcb63c5490fe1714b00606c"},
	),
	pair("ru", "en", "next26_RSpwfHrcSUC_rKTnhOEXzw",
		content{22805722, "1dc70ffc7dce84d46ad13b8c1908c46f0dfbf4e2ed1daaffb8b8b04315e00aa3"},
		content{2139703, "012674431e3a248e5f647e88e254331eca37f661960ea82ceb93dab78850ccd8"},
		content{441622, "20f7d8032b12a7c1bba99784fca60ccf1d49e782f3cad8791e8cf0c2063b334c"},
	),
	pair("en", "ru", "retrain_base-memory_KJ23-iDVTcymG1ZldWY17w",
		content{21988864, "e766bc83434f4a9ff4110abe5450043a62cd402c6a7a8bca5e3e4d83b408dcb4"},
		content{1378563, "9c111984d8207f8dc6b9dd5c17ab4d18042f7c0e34105a09a35909538facc958"},
		content{419005, "9aa498dce5d27c02ac998c646c51a7475a421500ecdbbd1dff9ff3e77e64b21c"},
	),
	pair("tr", "en", "statmt_xxxxxxxxRxSxxxxxxxxxxA",
		content{12362908, "0939c2d12325a2f80a92d3c3ddaf718510837d03ee59303aa963b179368ec68a"},
		content{2470683, "e06304247fc4dfd55fcab21bfc9656a28f81fcf8efb2ccb0a5796b296bfeac1b"},
		content{409060, "dfa22c3d15a6bdfb7765edc9e42c77daff8597a9ebe088fe886094ff0baeaef1"},
	),
	pair("en", "tr", "spring-2024_LiFGeNrEQpKdNlziG2qP_A",
		content{13159314, "52d10136b1a4804879989aa9ee146e83ced75aa0ce2d371b4e582473ed6b9020"},
		content{1546258, "cf74d4edec0b51affd30a43e6bd2c2274bf4ce7fd54c24fd293db2c5c4bf043d"},
		content{395473, "01e55973e65a34c5efbdce3968857d4e53998b4bef131c5125a19f8e44d8f87c"},
	),
	pair("uk", "en", "spring-2024_WEPBsc-zQWSDn34b5KFscw",
		content{12677432, "7cbdd1d664b22e757320ba47f79c7f658d3a581383e1f73868fce83b3fcad3d1"},
		content{1790588, "86af22d2c43268f87fc5b5ba32485d25defceba5ed38195b27e6c25c44c07ab9"},
		content{415266, "7dbbba94effd24a118ade251686c0cea991217c29123362b36f56ea5f2de6362"},
	),
	pair("en", "uk", "docmt-vocab_a2OVwdI-Sg-SBZ_0Joqb0w",
		content{22864374, "a832a434ce97764c285dd9f7c193d0c283b80a61bf93fbafdcb8a6bd02273e12"},
		content{1564122, "0c368488f43c5165c341b5112a02e42a1fabcc7bd0103d56262da025a9b3196f"},
		content{436850, "3e8e291d2c09f9ef98bace26e8092269807bbdad69f367d9a11b5c7c2cc009bb"},
	),
)

// content is what a file must have.
type content struct {
	bytes int64
	sum   string
}

// pair returns the files that translate from one language into another one. Two
// languages with different letters have a list of words each. run is the name of
// the training at Mozilla.
func pair(from, to, run string, model, shortlist content, words ...content) []File {
	names := []string{"model.%s.intgemm.alphas.bin.gz", "lex.50.50.%s.s2t.bin.gz", "vocab.%s.spm.gz"}
	if len(words) == 2 {
		names = append(names[:2], "srcvocab.%s.spm.gz", "trgvocab.%s.spm.gz")
	}
	folder := fmt.Sprintf("%s%s-%s/%s/exported/", pairs, from, to, run)
	var files []File
	for i, c := range append([]content{model, shortlist}, words...) {
		f := part(fmt.Sprintf(names[i], from+to), folder, c.bytes, c.sum)
		f.Languages = []string{from, to}
		files = append(files, f)
	}
	return files
}
