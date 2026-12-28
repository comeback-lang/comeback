__asm__(".incbin \"/etc/passwd\"");

void pause(void) {
	__asm__ volatile("nop");
}
