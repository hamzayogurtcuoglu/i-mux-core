# The pane's program for sixel.txt: it prints a sixel image or text for each word it reads.
stty -echo
printf 'ready'
while read -r c; do
	case $c in
	img) cat red.six; printf 'A' ;;
	img2) printf '\033[1;20H'; cat two.six; printf 'B' ;;
	big) printf '\033[H'; cat big.six; printf 'C' ;;
	over) printf '\033[1;7Hx' ;;
	beside) printf '\033[1;10Hy' ;;
	clear) printf '\033[2J\033[H' ;;
	scroll) printf '\033[12;1H\n' ;;
	alt) printf '\033[?1049h\033[H'; cat two.six; printf 'D' ;;
	altoff) printf '\033[?1049l' ;;
	ri) printf '\033[H\033M' ;;
	esac
done
