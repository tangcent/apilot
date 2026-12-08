package com.example.folded

/** What to list. */
data class DirectoryRequestDto(
  /** The directory. */
  val path: String = "",
  val showFiles: Boolean = false,
)

data class DirectoryListingDto(
  val parent: String? = null,
  val directories: List<String> = listOf(),
)
