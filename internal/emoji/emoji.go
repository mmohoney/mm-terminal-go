package emoji

import (
	"sort"
	"strings"
)

type Item struct {
	Name  string
	Glyph string
}

var All []Item

var byName = map[string]string{}

const table = `+1 👍
-1 👎
heart ❤️
smile 😄
smiley 😃
grinning 😀
grin 😁
laughing 😆
joy 😂
rofl 🤣
slightly_smiling_face 🙂
upside_down_face 🙃
wink 😉
blush 😊
innocent 😇
heart_eyes 😍
star_struck 🤩
kissing_heart 😘
yum 😋
stuck_out_tongue 😛
stuck_out_tongue_winking_eye 😜
sunglasses 😎
nerd_face 🤓
thinking_face 🤔
neutral_face 😐
expressionless 😑
unamused 😒
roll_eyes 🙄
smirk 😏
relieved 😌
pensive 😔
sleepy 😪
sleeping 😴
mask 😷
nauseated_face 🤢
sneezing_face 🤧
hot_face 🥵
cold_face 🥶
dizzy_face 😵
exploding_head 🤯
confused 😕
worried 😟
slightly_frowning_face 🙁
open_mouth 😮
hushed 😯
astonished 😲
flushed 😳
pleading_face 🥺
cry 😢
sob 😭
scream 😱
fearful 😨
cold_sweat 😰
disappointed_relieved 😥
sweat 😓
weary 😩
tired_face 😫
angry 😠
rage 😡
triumph 😤
sweat_smile 😅
hugging_face 🤗
zipper_mouth_face 🤐
face_with_monocle 🧐
partying_face 🥳
money_mouth_face 🤑
shushing_face 🤫
face_with_hand_over_mouth 🤭
saluting_face 🫡
melting_face 🫠
skull 💀
ghost 👻
alien 👽
robot 🤖
poop 💩
clown_face 🤡
see_no_evil 🙈
hear_no_evil 🙉
speak_no_evil 🙊
clap 👏
raised_hands 🙌
open_hands 👐
pray 🙏
handshake 🤝
muscle 💪
wave 👋
raised_hand ✋
ok_hand 👌
v ✌️
crossed_fingers 🤞
metal 🤘
point_up ☝️
point_down 👇
point_left 👈
point_right 👉
fist ✊
punch 👊
writing_hand ✍️
eyes 👀
eye 👁️
brain 🧠
tongue 👅
ear 👂
nose 👃
baby 👶
man 👨
woman 👩
person_shrugging 🤷
person_facepalming 🤦
bow 🙇
raising_hand 🙋
heartbeat 💓
broken_heart 💔
two_hearts 💕
sparkling_heart 💖
blue_heart 💙
green_heart 💚
yellow_heart 💛
purple_heart 💜
black_heart 🖤
orange_heart 🧡
white_heart 🤍
fire 🔥
100 💯
sparkles ✨
star ⭐
star2 🌟
boom 💥
zap ⚡
tada 🎉
confetti_ball 🎊
balloon 🎈
gift 🎁
trophy 🏆
medal 🏅
crown 👑
gem 💎
rocket 🚀
airplane ✈️
car 🚗
bus 🚌
train 🚆
bike 🚲
ship 🚢
house 🏠
office 🏢
hospital 🏥
bank 🏦
sun_with_face 🌞
sunny ☀️
cloud ☁️
rain_cloud 🌧️
snowflake ❄️
rainbow 🌈
umbrella ☂️
ocean 🌊
earth_americas 🌎
moon 🌙
dog 🐶
cat 🐱
mouse 🐭
rabbit 🐰
fox_face 🦊
bear 🐻
panda_face 🐼
lion 🦁
tiger 🐯
cow 🐮
pig 🐷
frog 🐸
monkey 🐵
chicken 🐔
penguin 🐧
bird 🐦
eagle 🦅
owl 🦉
bee 🐝
bug 🐛
butterfly 🦋
snail 🐌
turtle 🐢
snake 🐍
whale 🐳
dolphin 🐬
fish 🐟
octopus 🐙
unicorn 🦄
dragon 🐉
apple 🍎
green_apple 🍏
banana 🍌
grapes 🍇
strawberry 🍓
watermelon 🍉
lemon 🍋
peach 🍑
avocado 🥑
tomato 🍅
carrot 🥕
corn 🌽
pizza 🍕
hamburger 🍔
fries 🍟
hotdog 🌭
taco 🌮
burrito 🌯
sushi 🍣
ramen 🍜
cake 🍰
cookie 🍪
doughnut 🍩
ice_cream 🍨
chocolate_bar 🍫
candy 🍬
coffee ☕
tea 🍵
beer 🍺
beers 🍻
wine_glass 🍷
cocktail 🍸
champagne 🍾
soccer ⚽
basketball 🏀
football 🏈
baseball ⚾
tennis 🎾
golf ⛳
video_game 🎮
dart 🎯
game_die 🎲
musical_note 🎵
headphones 🎧
guitar 🎸
microphone 🎤
movie_camera 🎥
camera 📷
computer 💻
desktop_computer 🖥️
keyboard ⌨️
iphone 📱
telephone ☎️
battery 🔋
electric_plug 🔌
bulb 💡
flashlight 🔦
wrench 🔧
hammer 🔨
nut_and_bolt 🔩
gear ⚙️
lock 🔒
unlock 🔓
key 🔑
shield 🛡️
link 🔗
paperclip 📎
pushpin 📌
scissors ✂️
memo 📝
pencil2 ✏️
book 📖
books 📚
bookmark 🔖
newspaper 📰
email 📧
envelope ✉️
inbox_tray 📥
outbox_tray 📤
package 📦
mag 🔍
bell 🔔
no_bell 🔕
loudspeaker 📢
mega 📣
calendar 📅
clipboard 📋
chart_with_upwards_trend 📈
chart_with_downwards_trend 📉
bar_chart 📊
file_folder 📁
open_file_folder 📂
page_facing_up 📄
wastebasket 🗑️
moneybag 💰
dollar 💵
credit_card 💳
hourglass ⌛
hourglass_flowing_sand ⏳
watch ⌚
alarm_clock ⏰
stopwatch ⏱️
white_check_mark ✅
heavy_check_mark ✔️
ballot_box_with_check ☑️
x ❌
negative_squared_cross_mark ❎
heavy_multiplication_x ✖️
warning ⚠️
no_entry ⛔
no_entry_sign 🚫
stop_sign 🛑
question ❓
grey_question ❔
exclamation ❗
grey_exclamation ❕
bangbang ‼️
interrobang ⁉️
information_source ℹ️
arrow_up ⬆️
arrow_down ⬇️
arrow_left ⬅️
arrow_right ➡️
arrows_counterclockwise 🔄
repeat 🔁
fast_forward ⏩
rewind ⏪
pause_button ⏸️
play_or_pause_button ⏯️
new 🆕
ok 🆗
sos 🆘
cool 🆒
up 🆙
free 🆓
red_circle 🔴
large_blue_circle 🔵
white_circle ⚪
black_circle ⚫
large_orange_diamond 🔶
large_blue_diamond 🔷
triangular_flag_on_post 🚩
checkered_flag 🏁
construction 🚧
rotating_light 🚨
traffic_light 🚦
hourglass_done ⌛
recycle ♻️
infinity ♾️
plus ➕
heavy_plus_sign ➕
heavy_minus_sign ➖
copyright ©️
registered ®️
tm ™️
hash #️⃣
zero 0️⃣
one 1️⃣
two 2️⃣
three 3️⃣
four 4️⃣
five 5️⃣
six 6️⃣
seven 7️⃣
eight 8️⃣
nine 9️⃣
keycap_ten 🔟
lady_beetle 🐞
detective 🕵️
mag_right 🔎
test_tube 🧪
microscope 🔬
satellite 📡
floppy_disk 💾
cd 💿
battery_low 🪫
ladder 🪜
magic_wand 🪄
shrug 🤷
facepalm 🤦
thumbsup 👍
thumbsdown 👎
+1::skin-tone-2 👍🏻`

func init() {
	for _, l := range strings.Split(table, "\n") {
		f := strings.SplitN(strings.TrimSpace(l), " ", 2)
		if len(f) != 2 || strings.Contains(f[0], "::") {
			continue
		}
		if _, dup := byName[f[0]]; dup {
			continue
		}
		byName[f[0]] = f[1]
		All = append(All, Item{f[0], f[1]})
	}
}

var common = []string{"+1", "heart", "joy", "tada", "eyes", "white_check_mark", "pray", "fire", "100", "clap", "thinking_face", "rocket", "-1", "smile", "x", "warning"}

func Glyph(name string) string { return byName[name] }

func Common() []Item {
	var out []Item
	for _, n := range common {
		out = append(out, Item{n, byName[n]})
	}
	return out
}

func Search(q string) []Item {
	q = strings.ToLower(strings.Trim(q, ":"))
	if q == "" {
		return Common()
	}
	var pre, sub []Item
	for _, it := range All {
		switch {
		case strings.HasPrefix(it.Name, q):
			pre = append(pre, it)
		case strings.Contains(it.Name, q):
			sub = append(sub, it)
		}
	}
	sort.SliceStable(pre, func(i, j int) bool { return len(pre[i].Name) < len(pre[j].Name) })
	return append(pre, sub...)
}
