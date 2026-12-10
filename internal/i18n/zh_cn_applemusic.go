package i18n

// The Apple Music source's text (internal/applemusic) in Simplified Chinese.
var appleMusicChinese = map[string]string{

	"Apple Music didn't accept the sign-in. Sign in again.": "Apple Music 不接受当前登录，请重新登录。",
	"Apple Music didn't sign you in":                        "Apple Music 没有完成登录",
	"Apple Music doesn't have this":                         "Apple Music 上没有这个内容",
	"Apple Music has no AAC of this song":                   "Apple Music 没有这首歌的 AAC 音轨",
	"Apple Music sent no key for this song":                 "Apple Music 没有给出这首歌的密钥",
	"Apple Music sent no license":                           "Apple Music 没有返回许可证",
	"Apple Music won't play this song":                      "Apple Music 无法播放这首歌",
	"Artists|Apple Music":                                   "艺人",
	"Charts":                                                "排行榜",
	"Favorite Songs":                                        "喜爱歌曲",
	"New|Apple Music":                                       "新发现",
	"No such page":                                          "没有这个页面",
	"Personal mixes you add will appear here.":              "你添加的个人精选将显示在此处。",
	"Radio|Apple Music":                                     "广播",
	"Recently Added":                                        "最近添加",
	"Songs you uploaded can't be added back once deleted, so this album stays in your library": "你上传的歌曲删除后无法再添加回来，所以这张专辑会保留在资料库中",
	"The playlist changed elsewhere. Try again in a moment.":                                   "此播放列表已在别处更改，请稍后再试。",
	"There are no items in your library.":                                                      "你的资料库中没有任何项目。",
	"This song isn't available in your country or region":                                      "你所在的国家或地区不提供这首歌",
	"Account in %s":                                 "%s 的账户",
	"This account isn't here anymore":               "这个账户已经不在了",
	"Invalid verification code. Try again.":         "验证码无效，请重试。",
	"Sign in with your Apple ID again.":             "请重新使用 Apple ID 登录。",
	"Sign in with your Apple ID first.":             "请先使用 Apple ID 登录。",
	"Sign in with your Apple ID in the app":         "请在 App 内使用 Apple ID 登录",
	"This account isn't signed in with Apple ID":    "该账户未使用 Apple ID 登录",
	"Your Apple ID session expired. Sign in again.": "Apple ID 会话已过期，请重新登录。",
	"Apple requires a fresh Apple ID sign-in before viewing or unbinding authorized devices. Normal playback is unaffected — sign in again to continue.": "Apple 要求刚刚完成 Apple ID 重新验证后才能查看或解绑已授权设备（不影响正常播放）。请点击下方“重新登录验证”后继续。",
	"This Apple ID reached Apple's 10-device limit (3058). Open Manage Devices in Account settings to unbind an old device.":                             "该 Apple ID 已达 Apple 10 台设备上限（3058），请在账户设置中打开“管理设备槽位”解绑旧设备。",
	"The verification session expired. Click Sign In to start again.":                                                                                    "验证码会话已过期，请重新点击登录。",
	"Sign-in is already in progress. Try again in a moment.":                                                                                             "正在登录中，请稍后再试。",
	"You've reached the maximum number of signed-in Apple IDs.":                                                                                          "已登录的 Apple ID 数量已达上限。",
	"This Apple ID doesn't have an active Apple Music subscription.":                                                                                     "该 Apple ID 没有有效的 Apple Music 订阅。",
}

func init() {
	for en, zh := range appleMusicChinese {
		zhCN[en] = zh
	}
}
