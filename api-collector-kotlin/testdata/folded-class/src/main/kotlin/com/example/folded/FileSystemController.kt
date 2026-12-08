package com.example.folded

import org.springframework.http.MediaType
import org.springframework.security.access.prepost.PreAuthorize
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestMapping
import org.springframework.web.bind.annotation.RestController

@RestController
@RequestMapping("api/v1/filesystem", produces = [MediaType.APPLICATION_JSON_VALUE])
@PreAuthorize("hasRole('ADMIN')")
@Tag(name = Names.FILE_SYSTEM)
class FileSystemController {
  private val separator = "/"

  /** Lists a directory. */
  @PostMapping
  @Operation(
    summary = "Directory listing",
    description = "List folders and files.",
  )
  fun getDirectoryListing(
    @RequestBody(required = false) request: DirectoryRequestDto = DirectoryRequestDto(),
  ): DirectoryListingDto =
    if (request.path.isEmpty()) {
      DirectoryListingDto(directories = listOf())
    } else {
      DirectoryListingDto(parent = request.path + separator)
    }
}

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
